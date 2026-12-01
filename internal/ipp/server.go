package ipp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/OpenPrinting/goipp"
	"sharpbridge/internal/config"
	"sharpbridge/internal/jobs"
)

const ResourcePath = "/ipp/print"

var errTooLarge = errors.New("document too large")

type server struct {
	cfg config.Config
	q   *jobs.Queue
	p   jobs.Printer
}

// shareNamer is implemented by printers that know their Windows share name.
type shareNamer interface{ ShareName() string }

// NewServer returns the HTTP handler for the bridge: IPP on /ipp/print, a
// plain-text status page on /, and /info.json for the setup apps. URIs are
// built from the address each client used, so no address is configured.
func NewServer(cfg config.Config, q *jobs.Queue, p jobs.Printer) http.Handler {
	s := &server{cfg: cfg, q: q, p: p}
	mux := http.NewServeMux()
	mux.HandleFunc(ResourcePath, s.handleIPP)
	mux.HandleFunc("/{$}", s.handleStatus)
	mux.HandleFunc("/info.json", s.handleInfo)
	return mux
}

func (s *server) uriFor(r *http.Request) string {
	host := r.Host
	if host == "" {
		host = fmt.Sprintf("localhost:%d", s.cfg.Port)
	}
	return "ipp://" + host + ResourcePath
}

func (s *server) shareName() string {
	if sn, ok := s.p.(shareNamer); ok {
		return sn.ShareName()
	}
	return s.cfg.ShareName
}

func (s *server) handleInfo(w http.ResponseWriter, r *http.Request) {
	st := s.p.State()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"name":       s.cfg.AdvertisedName,
		"share_name": s.shareName(),
		"ready":      !st.Stopped,
		"ipp_uri":    s.uriFor(r),
		"location":   s.cfg.DisplayLocation(),
	})
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	st := s.p.State()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	state := "ready"
	if st.Stopped {
		state = "stopped: " + st.Message
	}
	fmt.Fprintf(w, "%s print bridge\nURI: %s\nWindows share: %s\nPrinter: %s\nJobs waiting: %d\n", s.cfg.AdvertisedName, s.uriFor(r), s.shareName(), state, s.q.QueuedJobs())
}

func (s *server) handleIPP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "IPP requires POST", http.StatusMethodNotAllowed)
		return
	}
	body := bufio.NewReader(r.Body)
	var m goipp.Message
	if err := m.Decode(body); err != nil {
		http.Error(w, "bad IPP request", http.StatusBadRequest)
		return
	}
	resp := s.dispatch(&m, body, s.uriFor(r))
	w.Header().Set("Content-Type", goipp.ContentType)
	b, err := resp.EncodeBytes()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Write(b)
	// Drain unread document data so the client sees the response cleanly.
	io.Copy(io.Discard, io.LimitReader(body, s.cfg.MaxJobBytes))
}

func (s *server) newResp(req *goipp.Message, st goipp.Status, msg string) *goipp.Message {
	resp := goipp.NewResponse(req.Version, st, req.RequestID)
	resp.Operation.Add(goipp.MakeAttribute("attributes-charset", goipp.TagCharset, goipp.String("utf-8")))
	resp.Operation.Add(goipp.MakeAttribute("attributes-natural-language", goipp.TagLanguage, goipp.String("en")))
	if msg != "" {
		resp.Operation.Add(goipp.MakeAttribute("status-message", goipp.TagText, goipp.String(msg)))
	}
	return resp
}

func (s *server) dispatch(m *goipp.Message, body *bufio.Reader, uri string) *goipp.Message {
	switch goipp.Op(m.Code) {
	case goipp.OpGetPrinterAttributes:
		resp := s.newResp(m, goipp.StatusOk, "")
		st := s.p.State()
		st.QueuedJobs = s.q.QueuedJobs()
		if !st.Stopped && st.QueuedJobs > 0 {
			st.Idle, st.Processing = false, true
		}
		resp.Printer = PrinterAttrs(s.cfg, uri, st)
		return resp
	case goipp.OpValidateJob:
		if !formatOK(m, nil) {
			return s.newResp(m, goipp.StatusErrorDocumentFormatNotSupported, "Only PDF is supported")
		}
		return s.newResp(m, goipp.StatusOk, "")
	case goipp.OpPrintJob:
		if !formatOK(m, body) {
			return s.newResp(m, goipp.StatusErrorDocumentFormatNotSupported, "Only PDF is supported")
		}
		j, err := s.q.Submit(s.limit(body), optionsFrom(m))
		if errors.Is(err, errTooLarge) {
			return s.newResp(m, goipp.StatusErrorRequestEntity, "Document is too large")
		}
		if err != nil {
			return s.newResp(m, goipp.StatusErrorInternal, err.Error())
		}
		return s.jobResp(m, *j, uri)
	case goipp.OpCreateJob:
		return s.jobResp(m, *s.q.Create(optionsFrom(m)), uri)
	case goipp.OpSendDocument:
		id, ok := jobIDFrom(m)
		if !ok {
			return s.newResp(m, goipp.StatusErrorBadRequest, "job-id required")
		}
		if !formatOK(m, body) {
			s.q.Cancel(id)
			return s.newResp(m, goipp.StatusErrorDocumentFormatNotSupported, "Only PDF is supported")
		}
		err := s.q.SendDocument(id, s.limit(body))
		switch {
		case errors.Is(err, jobs.ErrNotFound):
			return s.newResp(m, goipp.StatusErrorNotFound, "No such job")
		case errors.Is(err, jobs.ErrFinished):
			return s.newResp(m, goipp.StatusErrorNotPossible, "Job is not waiting for a document")
		case errors.Is(err, errTooLarge):
			return s.newResp(m, goipp.StatusErrorRequestEntity, "Document is too large")
		case err != nil:
			return s.newResp(m, goipp.StatusErrorInternal, err.Error())
		}
		j, _ := s.q.Get(id)
		return s.jobResp(m, j, uri)
	case goipp.OpGetJobAttributes:
		id, ok := jobIDFrom(m)
		if !ok {
			return s.newResp(m, goipp.StatusErrorBadRequest, "job-id required")
		}
		j, found := s.q.Get(id)
		if !found {
			return s.newResp(m, goipp.StatusErrorNotFound, "No such job")
		}
		return s.jobResp(m, j, uri)
	case goipp.OpGetJobs:
		which := "not-completed"
		if v := opString(m, "which-jobs"); v != "" {
			which = v
		}
		resp := s.newResp(m, goipp.StatusOk, "")
		resp.Groups = goipp.Groups{{Tag: goipp.TagOperationGroup, Attrs: resp.Operation}}
		for _, j := range s.q.List() {
			done := j.State >= jobs.Canceled
			if (which == "completed") != done {
				continue
			}
			resp.Groups.Add(goipp.Group{Tag: goipp.TagJobGroup, Attrs: s.jobAttrs(j, uri)})
		}
		return resp
	case goipp.OpCancelJob:
		id, ok := jobIDFrom(m)
		if !ok {
			return s.newResp(m, goipp.StatusErrorBadRequest, "job-id required")
		}
		switch err := s.q.Cancel(id); {
		case errors.Is(err, jobs.ErrNotFound):
			return s.newResp(m, goipp.StatusErrorNotFound, "No such job")
		case errors.Is(err, jobs.ErrFinished):
			return s.newResp(m, goipp.StatusErrorNotPossible, "Job already finished")
		}
		return s.newResp(m, goipp.StatusOk, "")
	}
	return s.newResp(m, goipp.StatusErrorOperationNotSupported, "")
}

// limit returns a reader that fails with errTooLarge past MaxJobBytes.
func (s *server) limit(r io.Reader) io.Reader {
	return &limitReader{r: r, left: s.cfg.MaxJobBytes}
}

type limitReader struct {
	r    io.Reader
	left int64
}

func (l *limitReader) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.left -= int64(n)
	if l.left < 0 {
		return n, errTooLarge
	}
	return n, err
}

// formatOK accepts application/pdf, or octet-stream / no format when the
// document starts with %PDF. body may be nil (Validate-Job).
func formatOK(m *goipp.Message, body *bufio.Reader) bool {
	f := opString(m, "document-format")
	switch f {
	case "application/pdf":
		return true
	case "", "application/octet-stream":
		if body == nil {
			return true
		}
		head, _ := body.Peek(4)
		return bytes.Equal(head, []byte("%PDF"))
	}
	return false
}

func opString(m *goipp.Message, name string) string {
	for _, a := range m.Operation {
		if a.Name == name && len(a.Values) > 0 {
			return a.Values[0].V.String()
		}
	}
	return ""
}

func jobIDFrom(m *goipp.Message) (int, bool) {
	for _, a := range m.Operation {
		if len(a.Values) == 0 {
			continue
		}
		switch a.Name {
		case "job-id":
			if v, ok := a.Values[0].V.(goipp.Integer); ok {
				return int(v), true
			}
		case "job-uri":
			u := a.Values[0].V.String()
			if i := strings.LastIndex(u, "/"); i >= 0 {
				if n, err := strconv.Atoi(u[i+1:]); err == nil {
					return n, true
				}
			}
		}
	}
	return 0, false
}

func optionsFrom(m *goipp.Message) jobs.PrintOptions {
	o := jobs.PrintOptions{Media: SupportedMedia[0].Name, Sides: "one-sided", Copies: 1}
	o.JobName = opString(m, "job-name")
	o.User = opString(m, "requesting-user-name")
	for _, a := range m.Job {
		if len(a.Values) == 0 {
			continue
		}
		v := a.Values[0].V
		switch a.Name {
		case "copies":
			if n, ok := v.(goipp.Integer); ok && n >= 1 && n <= 999 {
				o.Copies = int(n)
			}
		case "sides":
			for _, s := range SupportedSides {
				if v.String() == s {
					o.Sides = s
				}
			}
		case "media":
			for _, md := range SupportedMedia {
				if v.String() == md.Name {
					o.Media = md.Name
				}
			}
		case "media-col":
			if c, ok := v.(goipp.Collection); ok {
				if name, ok := mediaFromCol(goipp.Attributes(c)); ok {
					o.Media = name
				}
			}
		}
	}
	return o
}

func mediaFromCol(col goipp.Attributes) (string, bool) {
	for _, a := range col {
		if a.Name != "media-size" || len(a.Values) == 0 {
			continue
		}
		size, ok := a.Values[0].V.(goipp.Collection)
		if !ok {
			return "", false
		}
		var x, y int
		for _, d := range size {
			if len(d.Values) == 0 {
				continue
			}
			n, _ := d.Values[0].V.(goipp.Integer)
			switch d.Name {
			case "x-dimension":
				x = int(n)
			case "y-dimension":
				y = int(n)
			}
		}
		for _, m := range SupportedMedia {
			if abs(m.X-x) <= 100 && abs(m.Y-y) <= 100 {
				return m.Name, true
			}
		}
	}
	return "", false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (s *server) jobResp(m *goipp.Message, j jobs.Job, uri string) *goipp.Message {
	resp := s.newResp(m, goipp.StatusOk, "")
	resp.Job = s.jobAttrs(j, uri)
	return resp
}

func (s *server) jobAttrs(j jobs.Job, uri string) goipp.Attributes {
	var a goipp.Attributes
	add(&a, "job-id", goipp.TagInteger, goipp.Integer(j.ID))
	add(&a, "job-uri", goipp.TagURI, goipp.String(fmt.Sprintf("%s/jobs/%d", uri, j.ID)))
	add(&a, "job-printer-uri", goipp.TagURI, goipp.String(uri))
	add(&a, "job-state", goipp.TagEnum, goipp.Integer(j.State))
	reason := "none"
	switch j.State {
	case jobs.Completed:
		reason = "job-completed-successfully"
	case jobs.Canceled:
		reason = "job-canceled-by-user"
	case jobs.Aborted:
		reason = "aborted-by-system"
	case jobs.Processing:
		reason = "job-printing"
	}
	add(&a, "job-state-reasons", goipp.TagKeyword, goipp.String(reason))
	if j.StateMessage != "" {
		add(&a, "job-state-message", goipp.TagText, goipp.String(j.StateMessage))
	}
	name := j.Name
	if name == "" {
		name = "Untitled"
	}
	add(&a, "job-name", goipp.TagName, goipp.String(name))
	if j.User != "" {
		add(&a, "job-originating-user-name", goipp.TagName, goipp.String(j.User))
	}
	add(&a, "time-at-creation", goipp.TagInteger, goipp.Integer(int32(j.Created.Sub(startTime).Seconds())+1))
	return a
}
