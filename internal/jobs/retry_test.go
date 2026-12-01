package jobs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetryPrinterBecomesReady(t *testing.T) {
	var attempts atomic.Int32
	inner := &fakePrinter{}
	rp := NewRetryPrinter(func() (Printer, error) {
		if attempts.Add(1) < 3 {
			return nil, errors.New("spooler not ready")
		}
		return inner, nil
	}, 10*time.Millisecond, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if st := rp.State(); !st.Stopped {
		t.Fatalf("before ready: %+v", st)
	}
	rp.Start(ctx)
	deadline := time.Now().Add(time.Second)
	for rp.State().Stopped && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if rp.State().Stopped {
		t.Fatal("never became ready")
	}
	if attempts.Load() != 3 {
		t.Fatalf("attempts %d", attempts.Load())
	}
}

func TestRetryPrinterPrintBeforeReadyFails(t *testing.T) {
	rp := NewRetryPrinter(func() (Printer, error) { return nil, errors.New("no") }, time.Hour, nil)
	if err := rp.Print(context.Background(), "x.pdf", PrintOptions{}); err == nil {
		t.Fatal("want error")
	}
}
