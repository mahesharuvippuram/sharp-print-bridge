// Package jobs runs print jobs one at a time, in arrival order.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"sharpbridge/internal/state"
)

// State values are the IPP job-state enum.
type State int

const (
	Pending    State = 3
	Processing State = 5
	Canceled   State = 7
	Aborted    State = 8
	Completed  State = 9
)

const OfflineMessage = "Sharp printer is offline or out of paper"

type PrintOptions struct {
	Media   string
	Sides   string
	Copies  int
	JobName string
	User    string
}

type Printer interface {
	Print(ctx context.Context, pdfPath string, o PrintOptions) error
	State() state.PrinterState
}

type Job struct {
	ID           int
	State        State
	StateMessage string
	Name, User   string
	Created      time.Time
}

type entry struct {
	job      Job
	opts     PrintOptions
	path     string
	cancel   context.CancelFunc
	awaiting bool // created, document not yet received
}

var ErrNotFound = errors.New("job not found")
var ErrFinished = errors.New("job already finished")

const keepFinished = 500

// DefaultPerMB is the extra print time allowed per MB of PDF (rendering big
// jobs through the SPLC driver is slow).
const DefaultPerMB = 30 * time.Second

// TimeoutFor is the print deadline for a document of the given size.
func TimeoutFor(base, perMB time.Duration, bytes int64) time.Duration {
	return base + perMB*time.Duration(bytes>>20)
}

const idFile = "next-job-id"

type Queue struct {
	awaitTimeout time.Duration // Create-Job without Send-Document is aborted after this
	perMB        time.Duration
	p            Printer
	dir          string
	timeout      time.Duration
	mu           sync.Mutex
	nextID       int
	jobs         map[int]*entry
	order        []int
	pending      chan int
}

func NewQueue(p Printer, spoolDir string, timeout time.Duration) *Queue {
	return &Queue{p: p, dir: spoolDir, timeout: timeout, nextID: loadNextID(spoolDir), jobs: map[int]*entry{},
		pending: make(chan int, 1024), awaitTimeout: 5 * time.Minute, perMB: DefaultPerMB}
}

// loadNextID continues job numbering across service restarts so a Mac still
// tracking an old job ID never sees someone else's job under that number.
func loadNextID(dir string) int {
	b, err := os.ReadFile(filepath.Join(dir, idFile))
	if err != nil {
		return 1
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n < 1 || n > 2_000_000_000 {
		return 1
	}
	return n
}

func (q *Queue) saveNextIDLocked() {
	if os.MkdirAll(q.dir, 0o755) == nil {
		os.WriteFile(filepath.Join(q.dir, idFile), []byte(strconv.Itoa(q.nextID)), 0o644)
	}
}

// Submit spools r to disk and enqueues it. It returns before printing.
// On error no job is left behind.
func (q *Queue) Submit(r io.Reader, o PrintOptions) (*Job, error) {
	j := q.create(o, false)
	if err := q.SendDocument(j.ID, r); err != nil {
		q.mu.Lock()
		q.removeLocked(j.ID)
		q.mu.Unlock()
		return nil, err
	}
	got, _ := q.Get(j.ID)
	return &got, nil
}

// Create registers a job that waits for its document (IPP Create-Job).
func (q *Queue) Create(o PrintOptions) *Job { return q.create(o, true) }

func (q *Queue) create(o PrintOptions, visible bool) *Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	id := q.nextID
	q.nextID++
	if q.nextID > 2_000_000_000 {
		q.nextID = 1
	}
	q.saveNextIDLocked()
	e := &entry{job: Job{ID: id, State: Pending, Name: o.JobName, User: o.User, Created: time.Now()}, opts: o, awaiting: true}
	q.jobs[id] = e
	q.order = append(q.order, id)
	q.trimLocked()
	j := e.job
	if visible {
		time.AfterFunc(q.awaitTimeout, func() {
			q.mu.Lock()
			defer q.mu.Unlock()
			if e.awaiting && e.job.State == Pending {
				e.job.State = Aborted
				e.job.StateMessage = "Document was never received"
			}
		})
	}
	return &j
}

// SendDocument spools r for a job made by Create and enqueues it. If writing
// fails the job is aborted and the partial file removed.
func (q *Queue) SendDocument(id int, r io.Reader) error {
	q.mu.Lock()
	e, ok := q.jobs[id]
	if !ok {
		q.mu.Unlock()
		return ErrNotFound
	}
	if !e.awaiting || e.job.State != Pending {
		q.mu.Unlock()
		return ErrFinished
	}
	q.mu.Unlock()

	path := filepath.Join(q.dir, fmt.Sprintf("job-%d.pdf", id))
	err := os.MkdirAll(q.dir, 0o755)
	if err == nil {
		err = writeFile(path, r)
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	if err != nil {
		os.Remove(path)
		e.job.State = Aborted
		e.job.StateMessage = "Document could not be received"
		return err
	}
	if e.job.State == Canceled {
		os.Remove(path)
		return nil
	}
	e.path = path
	e.awaiting = false
	q.pending <- id
	return nil
}

func writeFile(path string, r io.Reader) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (q *Queue) removeLocked(id int) {
	delete(q.jobs, id)
	for i, x := range q.order {
		if x == id {
			q.order = append(q.order[:i], q.order[i+1:]...)
			break
		}
	}
}

func (q *Queue) trimLocked() {
	if len(q.order) <= keepFinished {
		return
	}
	kept := q.order[:0]
	excess := len(q.order) - keepFinished
	for _, id := range q.order {
		if e := q.jobs[id]; excess > 0 && (e == nil || e.job.State >= Canceled) {
			delete(q.jobs, id)
			excess--
			continue
		}
		kept = append(kept, id)
	}
	q.order = kept
}

func (q *Queue) Get(id int) (Job, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, ok := q.jobs[id]
	if !ok {
		return Job{}, false
	}
	return e.job, true
}

func (q *Queue) List() []Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]Job, 0, len(q.order))
	for _, id := range q.order {
		if e, ok := q.jobs[id]; ok {
			out = append(out, e.job)
		}
	}
	return out
}

// QueuedJobs counts jobs not yet finished.
func (q *Queue) QueuedJobs() int {
	n := 0
	for _, j := range q.List() {
		if j.State < Canceled {
			n++
		}
	}
	return n
}

func (q *Queue) Cancel(id int) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, ok := q.jobs[id]
	if !ok {
		return ErrNotFound
	}
	switch e.job.State {
	case Pending:
		e.job.State = Canceled
		if e.path != "" {
			os.Remove(e.path)
		}
	case Processing:
		e.job.State = Canceled
		if e.cancel != nil {
			e.cancel()
		}
	default:
		return ErrFinished
	}
	return nil
}

// Start runs a single worker until ctx is done.
func (q *Queue) Start(ctx context.Context) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case id := <-q.pending:
				q.run(ctx, id)
			}
		}
	}()
}

func (q *Queue) run(parent context.Context, id int) {
	q.mu.Lock()
	e, ok := q.jobs[id]
	if !ok || e.job.State != Pending {
		q.mu.Unlock()
		return
	}
	var size int64
	if fi, err := os.Stat(e.path); err == nil {
		size = fi.Size()
	}
	ctx, cancel := context.WithTimeout(parent, TimeoutFor(q.timeout, q.perMB, size))
	defer cancel()
	e.cancel = cancel
	e.job.State = Processing
	q.mu.Unlock()

	err := q.p.Print(ctx, e.path, e.opts)
	os.Remove(e.path)

	q.mu.Lock()
	defer q.mu.Unlock()
	if e.job.State == Canceled {
		return
	}
	if err != nil {
		e.job.State = Aborted
		e.job.StateMessage = OfflineMessage
		return
	}
	e.job.State = Completed
}
