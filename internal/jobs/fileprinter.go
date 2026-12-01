package jobs

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"sharpbridge/internal/state"
)

// FilePrinter is a development Printer that saves each PDF into Dir.
type FilePrinter struct {
	Dir string
	Log func(format string, args ...any)
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func (f FilePrinter) Print(ctx context.Context, pdfPath string, o PrintOptions) error {
	if err := os.MkdirAll(f.Dir, 0o755); err != nil {
		return err
	}
	name := unsafeChars.ReplaceAllString(o.JobName, "_")
	dst := filepath.Join(f.Dir, fmt.Sprintf("%s-%s.pdf", time.Now().Format("20060102-150405.000"), name))
	in, err := os.Open(pdfPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if f.Log != nil {
		f.Log("printed %q to %s (media=%s sides=%s copies=%d)", o.JobName, dst, o.Media, o.Sides, o.Copies)
	}
	return out.Close()
}

func (FilePrinter) State() state.PrinterState { return state.PrinterState{Idle: true} }
