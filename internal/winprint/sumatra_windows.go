//go:build windows

package winprint

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"sharpbridge/internal/config"
	"sharpbridge/internal/jobs"
	"sharpbridge/internal/state"
)

const createNoWindow = 0x08000000

type sumatraPrinter struct {
	name, share, sumatra string

	mu      sync.Mutex
	cached  state.PrinterState
	checked time.Time
}

// New picks the Sharp's Windows queue (see ChoosePrinter) and returns a
// Printer that drives it via SumatraPDF.
func New(cfg config.Config) (jobs.Printer, error) {
	out, err := powershell("ConvertTo-Json -Compress -InputObject @(Get-Printer | Select-Object Name,DriverName,Shared,ShareName)")
	if err != nil {
		return nil, fmt.Errorf("listing Windows printers: %w", err)
	}
	chosen, err := ChoosePrinter(ParsePrinters([]byte(out)), cfg)
	if err != nil {
		return nil, err
	}
	sumatra := cfg.SumatraPath
	if sumatra == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		sumatra = filepath.Join(filepath.Dir(exe), "SumatraPDF.exe")
	}
	if _, err := os.Stat(sumatra); err != nil {
		return nil, fmt.Errorf("SumatraPDF not found at %s: %w", sumatra, err)
	}
	share := ""
	if chosen.Shared {
		share = chosen.ShareName
	}
	return &sumatraPrinter{name: chosen.Name, share: share, sumatra: sumatra}, nil
}

// ShareName is the printer's Windows share name ("" if not shared), which the
// Windows setup app connects to.
func (p *sumatraPrinter) ShareName() string { return p.share }

// Name is the Windows printer queue being used.
func (p *sumatraPrinter) Name() string { return p.name }

// Print waits for the printer to be usable, hands the PDF to the Windows
// spooler via SumatraPDF, then watches the spooled job until it has gone to
// the printer. If the printer is offline/out of paper, or ctx expires, the
// Windows job is removed and an error returned so the Mac sees the job abort
// instead of "completed" (and nothing prints hours later).
func (p *sumatraPrinter) Print(ctx context.Context, pdfPath string, o jobs.PrintOptions) error {
	if err := p.waitUsable(ctx); err != nil {
		return err
	}
	before := map[int]bool{}
	for _, j := range p.spoolJobs() {
		before[j.ID] = true
	}

	cmd := exec.CommandContext(ctx, p.sumatra, SumatraArgs(p.name, pdfPath, o)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		p.removeJobs(before)
		return fmt.Errorf("printing timed out or was cancelled: %w", ctx.Err())
	}
	if err != nil {
		p.removeJobs(before)
		return fmt.Errorf("SumatraPDF failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	defer p.invalidate()
	return p.watch(ctx, before)
}

// stoppedGrace is how long the printer may report offline while our job waits
// before we give up (covers brief "busy"/warm-up states).
const stoppedGrace = 60 * time.Second

func (p *sumatraPrinter) watch(ctx context.Context, before map[int]bool) error {
	var stoppedSince time.Time
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		mine := OurNewJobs(before, p.spoolJobs(), ourUsers())
		if len(mine) == 0 {
			return nil // left the queue: sent to the printer
		}
		for _, j := range mine {
			if JobFailed(j.Status) {
				p.removeJobs(before)
				return fmt.Errorf("Windows reports job %d stuck (status %d)", j.ID, j.Status)
			}
		}
		p.invalidate()
		if p.State().Stopped {
			if stoppedSince.IsZero() {
				stoppedSince = time.Now()
			} else if time.Since(stoppedSince) > stoppedGrace {
				p.removeJobs(before)
				return fmt.Errorf("printer offline while job waiting")
			}
		} else {
			stoppedSince = time.Time{}
		}
		select {
		case <-ctx.Done():
			p.removeJobs(before)
			return fmt.Errorf("job did not reach the printer in time: %w", ctx.Err())
		case <-tick.C:
		}
	}
}

// waitUsable waits (up to ctx) while the printer reports stopped, so a job is
// not handed to Windows just to sit in its queue.
func (p *sumatraPrinter) waitUsable(ctx context.Context) error {
	for {
		p.invalidate()
		if !p.State().Stopped {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("printer stayed offline: %w", ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}
}

func (p *sumatraPrinter) spoolJobs() []SpoolJob {
	out, err := powershell(fmt.Sprintf(
		"ConvertTo-Json -Compress -InputObject @(Get-PrintJob -PrinterName '%s' | Select-Object Id,UserName,@{n='JobStatus';e={[uint32]$_.JobStatus}})",
		psQuote(p.name)))
	if err != nil {
		return nil
	}
	return ParseSpoolJobs([]byte(out))
}

// removeJobs deletes our jobs that were not in the queue before this print.
func (p *sumatraPrinter) removeJobs(before map[int]bool) {
	for _, j := range OurNewJobs(before, p.spoolJobs(), ourUsers()) {
		powershell(fmt.Sprintf("Remove-PrintJob -PrinterName '%s' -ID %d", psQuote(p.name), j.ID))
	}
}

func (p *sumatraPrinter) invalidate() {
	p.mu.Lock()
	p.checked = time.Time{}
	p.mu.Unlock()
}

// ourUsers are the names Windows records on jobs this process submits
// (SYSTEM when running as the service).
func ourUsers() []string { return []string{"SYSTEM", os.Getenv("USERNAME")} }

func (p *sumatraPrinter) State() state.PrinterState {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.checked) < 30*time.Second {
		return p.cached
	}
	out, err := powershell(fmt.Sprintf(
		"Get-Printer -Name '%s' | Select-Object PrinterStatus,WorkOffline,JobCount | ConvertTo-Json -Compress",
		psQuote(p.name)))
	if err != nil {
		p.cached = state.PrinterState{Stopped: true, Reasons: []string{"offline-report"}, Message: jobs.OfflineMessage}
	} else {
		p.cached = ParseStatus([]byte(out))
	}
	p.checked = time.Now()
	return p.cached
}

func psQuote(s string) string { return strings.ReplaceAll(s, "'", "''") }

func powershell(script string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return "", err
	}
	return string(out), nil
}
