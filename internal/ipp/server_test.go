package ipp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OpenPrinting/goipp"
	"sharpbridge/internal/config"
	"sharpbridge/internal/jobs"
	"sharpbridge/internal/state"
)

type recPrinter struct {
	mu    sync.Mutex
	opts  []jobs.PrintOptions
	block chan struct{}
}

func (r *recPrinter) Print(ctx context.Context, p string, o jobs.PrintOptions) error {
	if r.block != nil {
		select {
		case <-r.block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r.mu.Lock()
	r.opts = append(r.opts, o)
	r.mu.Unlock()
	return nil
}
func (r *recPrinter) State() state.PrinterState { return state.PrinterState{Idle: true} }
func (r *recPrinter) ShareName() string         { return "SHARP" }
func (r *recPrinter) printed() []jobs.PrintOptions {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]jobs.PrintOptions(nil), r.opts...)
}

type rig struct {
	srv *httptest.Server
	q   *jobs.Queue
	p   *recPrinter
}

func newRig(t *testing.T, cfg config.Config, p *recPrinter) *rig {
	q := jobs.NewQueue(p, t.TempDir(), 5*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	q.Start(ctx)
	srv := httptest.NewServer(NewServer(cfg, q, p))
	t.Cleanup(srv.Close)
	return &rig{srv, q, p}
}

func req(op goipp.Op) *goipp.Message {
	m := goipp.NewRequest(goipp.DefaultVersion, op, 7)
	m.Operation.Add(goipp.MakeAttribute("attributes-charset", goipp.TagCharset, goipp.String("utf-8")))
	m.Operation.Add(goipp.MakeAttribute("attributes-natural-language", goipp.TagLanguage, goipp.String("en")))
	m.Operation.Add(goipp.MakeAttribute("printer-uri", goipp.TagURI, goipp.String(testURI)))
	return m
}

func (r *rig) send(t *testing.T, m *goipp.Message, doc []byte) *goipp.Message {
	t.Helper()
	b, err := m.EncodeBytes()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(r.srv.URL+"/ipp/print", goipp.ContentType, bytes.NewReader(append(b, doc...)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out goipp.Message
	if err := out.Decode(resp.Body); err != nil {
		t.Fatal(err)
	}
	if out.RequestID != 7 {
		t.Fatalf("request id %d", out.RequestID)
	}
	return &out
}

func status(m *goipp.Message) goipp.Status { return goipp.Status(m.Code) }

func jobID(t *testing.T, m *goipp.Message) int {
	t.Helper()
	x, ok := find(m.Job, "job-id")
	if !ok {
		t.Fatalf("no job-id in %v", m.Job)
	}
	return int(x.Values[0].V.(goipp.Integer))
}

func waitPrinted(t *testing.T, p *recPrinter, n int) []jobs.PrintOptions {
	t.Helper()
	for i := 0; i < 200; i++ {
		if o := p.printed(); len(o) >= n {
			return o
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("printed %d jobs, want %d", len(p.printed()), n)
	return nil
}

var pdf = []byte("%PDF-1.4\n1 0 obj\n%%EOF\n")

func TestGetPrinterAttributes(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	out := r.send(t, req(goipp.OpGetPrinterAttributes), nil)
	if status(out) != goipp.StatusOk {
		t.Fatalf("status %v", status(out))
	}
	if got := first(t, out.Printer, "printer-name"); got != "Sharp AR-6020D" {
		t.Fatalf("printer-name %q", got)
	}
}

func TestPrintJobPDF(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	m := req(goipp.OpPrintJob)
	m.Operation.Add(goipp.MakeAttribute("job-name", goipp.TagName, goipp.String("report")))
	m.Operation.Add(goipp.MakeAttribute("document-format", goipp.TagMimeType, goipp.String("application/pdf")))
	m.Job.Add(goipp.MakeAttribute("copies", goipp.TagInteger, goipp.Integer(2)))
	m.Job.Add(goipp.MakeAttribute("sides", goipp.TagKeyword, goipp.String("two-sided-long-edge")))
	m.Job.Add(goipp.MakeAttribute("media", goipp.TagKeyword, goipp.String("iso_a3_297x420mm")))
	out := r.send(t, m, pdf)
	if status(out) != goipp.StatusOk || jobID(t, out) < 1 {
		t.Fatalf("status %v", status(out))
	}
	o := waitPrinted(t, r.p, 1)[0]
	if o.Copies != 2 || o.Sides != "two-sided-long-edge" || o.Media != "iso_a3_297x420mm" || o.JobName != "report" {
		t.Fatalf("opts %+v", o)
	}
}

func TestPrintJobMediaColAndDefaults(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	m := req(goipp.OpPrintJob)
	var size, col goipp.Attributes
	size.Add(goipp.MakeAttribute("x-dimension", goipp.TagInteger, goipp.Integer(21590)))
	size.Add(goipp.MakeAttribute("y-dimension", goipp.TagInteger, goipp.Integer(27940)))
	col.Add(goipp.MakeAttribute("media-size", goipp.TagBeginCollection, goipp.Collection(size)))
	m.Job.Add(goipp.MakeAttribute("media-col", goipp.TagBeginCollection, goipp.Collection(col)))
	r.send(t, m, pdf)
	o := waitPrinted(t, r.p, 1)[0]
	if o.Media != "na_letter_8.5x11in" || o.Copies != 1 || o.Sides != "one-sided" {
		t.Fatalf("opts %+v", o)
	}
}

func TestPrintJobRejectsPostScript(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	m := req(goipp.OpPrintJob)
	m.Operation.Add(goipp.MakeAttribute("document-format", goipp.TagMimeType, goipp.String("application/postscript")))
	out := r.send(t, m, []byte("%!PS"))
	if status(out) != goipp.StatusErrorDocumentFormatNotSupported {
		t.Fatalf("status %v", status(out))
	}
}

func TestOctetStreamSniffedAsPDF(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	m := req(goipp.OpPrintJob)
	m.Operation.Add(goipp.MakeAttribute("document-format", goipp.TagMimeType, goipp.String("application/octet-stream")))
	if out := r.send(t, m, pdf); status(out) != goipp.StatusOk {
		t.Fatalf("status %v", status(out))
	}
	m = req(goipp.OpPrintJob)
	m.Operation.Add(goipp.MakeAttribute("document-format", goipp.TagMimeType, goipp.String("application/octet-stream")))
	if out := r.send(t, m, []byte("%!PS-Adobe")); status(out) != goipp.StatusErrorDocumentFormatNotSupported {
		t.Fatalf("non-pdf octet-stream status %v", status(out))
	}
}

func TestTooLarge(t *testing.T) {
	cfg := config.Default()
	cfg.MaxJobBytes = 1024
	r := newRig(t, cfg, &recPrinter{})
	out := r.send(t, req(goipp.OpPrintJob), append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), 2048)...))
	if status(out) != goipp.StatusErrorRequestEntity {
		t.Fatalf("status %v", status(out))
	}
	if n := len(r.q.List()); n != 0 {
		t.Fatalf("%d jobs created", n)
	}
}

func TestCreateJobSendDocument(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	c := req(goipp.OpCreateJob)
	c.Job.Add(goipp.MakeAttribute("copies", goipp.TagInteger, goipp.Integer(3)))
	out := r.send(t, c, nil)
	id := jobID(t, out)
	s := req(goipp.OpSendDocument)
	s.Operation.Add(goipp.MakeAttribute("job-id", goipp.TagInteger, goipp.Integer(id)))
	s.Operation.Add(goipp.MakeAttribute("last-document", goipp.TagBoolean, goipp.Boolean(true)))
	s.Operation.Add(goipp.MakeAttribute("document-format", goipp.TagMimeType, goipp.String("application/pdf")))
	if out := r.send(t, s, pdf); status(out) != goipp.StatusOk {
		t.Fatalf("send-document status %v", status(out))
	}
	if o := waitPrinted(t, r.p, 1)[0]; o.Copies != 3 {
		t.Fatalf("opts %+v", o)
	}
}

func TestGetJobsAndCancel(t *testing.T) {
	p := &recPrinter{block: make(chan struct{})}
	r := newRig(t, config.Default(), p)
	defer close(p.block)
	id1 := jobID(t, r.send(t, req(goipp.OpPrintJob), pdf))
	id2 := jobID(t, r.send(t, req(goipp.OpPrintJob), pdf))

	out := r.send(t, req(goipp.OpGetJobs), nil)
	n := 0
	for _, g := range out.Groups {
		if g.Tag == goipp.TagJobGroup {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("Get-Jobs returned %d jobs", n)
	}

	c := req(goipp.OpCancelJob)
	c.Operation.Add(goipp.MakeAttribute("job-id", goipp.TagInteger, goipp.Integer(id2)))
	if out := r.send(t, c, nil); status(out) != goipp.StatusOk {
		t.Fatalf("cancel status %v", status(out))
	}
	g := req(goipp.OpGetJobAttributes)
	g.Operation.Add(goipp.MakeAttribute("job-id", goipp.TagInteger, goipp.Integer(id2)))
	out = r.send(t, g, nil)
	if got := first(t, out.Job, "job-state"); got != "7" {
		t.Fatalf("job-state %s", got)
	}
	_ = id1
	missing := req(goipp.OpGetJobAttributes)
	missing.Operation.Add(goipp.MakeAttribute("job-id", goipp.TagInteger, goipp.Integer(999)))
	if out := r.send(t, missing, nil); status(out) != goipp.StatusErrorNotFound {
		t.Fatalf("missing job status %v", status(out))
	}
}

func TestUnknownOperation(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	out := r.send(t, req(goipp.OpPausePrinter), nil)
	if status(out) != goipp.StatusErrorOperationNotSupported {
		t.Fatalf("status %v", status(out))
	}
}

func TestWrongPath404(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	resp, err := http.Post(r.srv.URL+"/other", goipp.ContentType, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 404 {
		t.Fatalf("code %d", resp.StatusCode)
	}
}

func TestStatusPage(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	resp, err := http.Get(r.srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	b.ReadFrom(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(b.String(), "Sharp AR-6020D") {
		t.Fatalf("%d %q", resp.StatusCode, b.String())
	}
}

func TestURIsFollowRequestHost(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	out := r.send(t, req(goipp.OpGetPrinterAttributes), nil)
	host := strings.TrimPrefix(r.srv.URL, "http://")
	if got := first(t, out.Printer, "printer-uri-supported"); got != "ipp://"+host+"/ipp/print" {
		t.Fatalf("printer-uri-supported %q", got)
	}
	j := r.send(t, req(goipp.OpPrintJob), pdf)
	if got := first(t, j.Job, "job-uri"); !strings.HasPrefix(got, "ipp://"+host+"/ipp/print/jobs/") {
		t.Fatalf("job-uri %q", got)
	}
}

func TestInfoJSON(t *testing.T) {
	r := newRig(t, config.Default(), &recPrinter{})
	resp, err := http.Get(r.srv.URL + "/info.json")
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Name      string `json:"name"`
		ShareName string `json:"share_name"`
		Ready     bool   `json:"ready"`
		IPPURI    string `json:"ipp_uri"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(r.srv.URL, "http://")
	if info.Name != "Sharp AR-6020D" || info.ShareName != "SHARP" || !info.Ready || info.IPPURI != "ipp://"+host+"/ipp/print" {
		t.Fatalf("info %+v", info)
	}
}
