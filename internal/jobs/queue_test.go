package jobs

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sharpbridge/internal/state"
)

type fakePrinter struct {
	mu       sync.Mutex
	calls    []PrintOptions
	paths    []string
	inFlight atomic.Int32
	maxIn    atomic.Int32
	err      error
	block    chan struct{} // if non-nil, Print waits on it or ctx
	ctxDone  atomic.Bool
}

func (f *fakePrinter) Print(ctx context.Context, p string, o PrintOptions) error {
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		m := f.maxIn.Load()
		if n <= m || f.maxIn.CompareAndSwap(m, n) {
			break
		}
	}
	if _, err := os.Stat(p); err != nil {
		return err
	}
	f.mu.Lock()
	f.calls = append(f.calls, o)
	f.paths = append(f.paths, p)
	f.mu.Unlock()
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			f.ctxDone.Store(true)
			return ctx.Err()
		}
	}
	time.Sleep(5 * time.Millisecond)
	return f.err
}

func (f *fakePrinter) State() state.PrinterState { return state.PrinterState{Idle: true} }

func waitFinal(t *testing.T, q *Queue, id int) Job {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		j, ok := q.Get(id)
		if ok && j.State >= Canceled {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	j, _ := q.Get(id)
	t.Fatalf("job %d not final: %+v", id, j)
	return j
}

func newQ(t *testing.T, p Printer, timeout time.Duration) *Queue {
	q := NewQueue(p, t.TempDir(), timeout)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	q.Start(ctx)
	return q
}

func TestJobsRunInOrder(t *testing.T) {
	f := &fakePrinter{}
	q := newQ(t, f, time.Second)
	var ids []int
	for _, name := range []string{"a", "b", "c"} {
		j, err := q.Submit(strings.NewReader("%PDF-1.4"), PrintOptions{JobName: name, Copies: 1})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, j.ID)
	}
	for _, id := range ids {
		waitFinal(t, q, id)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 3 || f.calls[0].JobName != "a" || f.calls[1].JobName != "b" || f.calls[2].JobName != "c" {
		t.Fatalf("order: %+v", f.calls)
	}
	if f.maxIn.Load() != 1 {
		t.Fatalf("max concurrent = %d", f.maxIn.Load())
	}
	if f.paths[0] == f.paths[1] {
		t.Fatal("spool paths collide")
	}
}

func TestJobCompleted(t *testing.T) {
	f := &fakePrinter{}
	q := newQ(t, f, time.Second)
	j, _ := q.Submit(strings.NewReader("%PDF-1.4"), PrintOptions{Copies: 1})
	if got := waitFinal(t, q, j.ID); got.State != Completed {
		t.Fatalf("state %v", got.State)
	}
	if _, err := os.Stat(f.paths[0]); !os.IsNotExist(err) {
		t.Fatal("spool file not deleted")
	}
}

func TestJobPrintErrorAborts(t *testing.T) {
	q := newQ(t, &fakePrinter{err: errors.New("offline")}, time.Second)
	j, _ := q.Submit(strings.NewReader("%PDF-1.4"), PrintOptions{Copies: 1})
	got := waitFinal(t, q, j.ID)
	if got.State != Aborted || got.StateMessage != "Sharp printer is offline or out of paper" {
		t.Fatalf("got %+v", got)
	}
}

func TestJobTimeoutAborts(t *testing.T) {
	f := &fakePrinter{block: make(chan struct{})}
	q := newQ(t, f, 50*time.Millisecond)
	start := time.Now()
	j, _ := q.Submit(strings.NewReader("%PDF-1.4"), PrintOptions{Copies: 1})
	got := waitFinal(t, q, j.ID)
	if got.State != Aborted || time.Since(start) > time.Second || !f.ctxDone.Load() {
		t.Fatalf("got %+v ctxDone=%v", got, f.ctxDone.Load())
	}
}

func TestCancelPending(t *testing.T) {
	f := &fakePrinter{block: make(chan struct{})}
	q := newQ(t, f, 5*time.Second)
	j1, _ := q.Submit(strings.NewReader("%PDF-1.4"), PrintOptions{JobName: "one", Copies: 1})
	j2, _ := q.Submit(strings.NewReader("%PDF-1.4"), PrintOptions{JobName: "two", Copies: 1})
	if err := q.Cancel(j2.ID); err != nil {
		t.Fatal(err)
	}
	close(f.block)
	waitFinal(t, q, j1.ID)
	if got := waitFinal(t, q, j2.ID); got.State != Canceled {
		t.Fatalf("j2 state %v", got.State)
	}
	time.Sleep(30 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c.JobName == "two" {
			t.Fatal("canceled job printed")
		}
	}
}

func TestJobIDsContinueAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	q1 := NewQueue(&fakePrinter{}, dir, time.Second)
	a := q1.Create(PrintOptions{})
	b := q1.Create(PrintOptions{})
	q2 := NewQueue(&fakePrinter{}, dir, time.Second) // service restarted
	c := q2.Create(PrintOptions{})
	if !(a.ID < b.ID && b.ID < c.ID) {
		t.Fatalf("ids %d %d %d must keep increasing across restarts", a.ID, b.ID, c.ID)
	}
}

func TestCreatedJobWithoutDocumentAborts(t *testing.T) {
	q := NewQueue(&fakePrinter{}, t.TempDir(), time.Second)
	q.awaitTimeout = 30 * time.Millisecond
	j := q.Create(PrintOptions{})
	got := waitFinal(t, q, j.ID)
	if got.State != Aborted || got.StateMessage != "Document was never received" {
		t.Fatalf("got %+v", got)
	}
	if n := q.QueuedJobs(); n != 0 {
		t.Fatalf("queued = %d", n)
	}
}

func TestTrimSkipsUnfinished(t *testing.T) {
	q := NewQueue(&fakePrinter{}, t.TempDir(), time.Second)
	q.awaitTimeout = time.Hour
	q.Create(PrintOptions{}) // stays pending
	q.mu.Lock()
	for i := 0; i < keepFinished+10; i++ {
		id := q.nextID
		q.nextID++
		q.jobs[id] = &entry{job: Job{ID: id, State: Completed}}
		q.order = append(q.order, id)
		q.trimLocked()
	}
	n := len(q.order)
	q.mu.Unlock()
	if n > keepFinished+1 {
		t.Fatalf("history grew to %d", n)
	}
}

func TestTimeoutScalesWithSize(t *testing.T) {
	base := 5 * time.Minute
	if got := TimeoutFor(base, 30*time.Second, 500<<10); got != base {
		t.Fatalf("500 KB: %v", got)
	}
	if got := TimeoutFor(base, 30*time.Second, 100<<20); got != base+50*time.Minute {
		t.Fatalf("100 MB: %v", got)
	}
}

func TestLargeJobGetsLongerTimeout(t *testing.T) {
	f := &fakePrinter{block: make(chan struct{})}
	q := newQ(t, f, 50*time.Millisecond)
	q.perMB = 200 * time.Millisecond
	big := strings.NewReader("%PDF-1.4" + strings.Repeat("x", 2<<20))
	j, _ := q.Submit(big, PrintOptions{Copies: 1})
	time.Sleep(150 * time.Millisecond)
	if got, _ := q.Get(j.ID); got.State != Processing {
		t.Fatalf("2 MB job should still be printing at 150ms, got %+v", got)
	}
	close(f.block)
	waitFinal(t, q, j.ID)
}
