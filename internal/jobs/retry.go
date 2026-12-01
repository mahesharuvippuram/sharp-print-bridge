package jobs

import (
	"context"
	"errors"
	"sync"
	"time"

	"sharpbridge/internal/state"
)

// RetryPrinter keeps trying to create the real Printer in the background, so
// the service starts (and Macs can connect) even if the Windows spooler is
// not ready yet at boot. Until then it reports the printer as stopped.
type RetryPrinter struct {
	newFn func() (Printer, error)
	every time.Duration
	logf  func(string, ...any)

	mu    sync.Mutex
	inner Printer
}

func NewRetryPrinter(newFn func() (Printer, error), every time.Duration, logf func(string, ...any)) *RetryPrinter {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &RetryPrinter{newFn: newFn, every: every, logf: logf}
}

// Start tries immediately, then every interval until it succeeds or ctx ends.
func (r *RetryPrinter) Start(ctx context.Context) {
	go func() {
		for {
			p, err := r.newFn()
			if err == nil {
				r.mu.Lock()
				r.inner = p
				r.mu.Unlock()
				r.logf("printer ready")
				return
			}
			r.logf("printer not ready, retrying in %s: %v", r.every, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(r.every):
			}
		}
	}()
}

// Inner returns the real printer once ready.
func (r *RetryPrinter) Inner() Printer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.inner
}

// ShareName forwards the Windows share name once the printer is ready.
func (r *RetryPrinter) ShareName() string {
	if sn, ok := r.Inner().(interface{ ShareName() string }); ok {
		return sn.ShareName()
	}
	return ""
}

func (r *RetryPrinter) Print(ctx context.Context, path string, o PrintOptions) error {
	p := r.Inner()
	if p == nil {
		return errors.New("the Sharp printer was not found on the print PC yet")
	}
	return p.Print(ctx, path, o)
}

func (r *RetryPrinter) State() state.PrinterState {
	p := r.Inner()
	if p == nil {
		return state.PrinterState{Stopped: true, Reasons: []string{"offline-report"}, Message: OfflineMessage}
	}
	return p.State()
}
