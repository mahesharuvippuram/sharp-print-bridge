// Command sharpbridge is the IPP print bridge for the Sharp AR-6020D.
//
//	sharpbridge run [--config path] [--dev-out DIR] [--port N]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"sharpbridge/internal/config"
	"sharpbridge/internal/ipp"
	"sharpbridge/internal/jobs"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "run" {
		if err := cmdRun(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := platformMain(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func defaultConfigPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "sharpbridge.json"
	}
	return filepath.Join(filepath.Dir(exe), "sharpbridge.json")
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cfgPath := fs.String("config", defaultConfigPath(), "config file")
	devOut := fs.String("dev-out", "", "save PDFs to this folder instead of printing (testing)")
	port := fs.Int("port", 0, "override listen port")
	fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Port = *port
	}
	cfg.Hostname, _ = os.Hostname()
	var p jobs.Printer
	if *devOut != "" {
		cfg.SpoolDir = filepath.Join(os.TempDir(), "sharpbridge-spool")
		p = jobs.FilePrinter{Dir: *devOut, Log: log.Printf}
	} else if p, err = newPrinter(cfg); err != nil {
		return err
	}
	b, err := start(context.Background(), cfg, p)
	if err != nil {
		return err
	}
	log.Printf("bridge listening on %s, URI %s", b.addr, uriFor("localhost", cfg.Port))
	return b.wait()
}

func uriFor(host string, port int) string {
	return fmt.Sprintf("ipp://%s:%d%s", host, port, ipp.ResourcePath)
}

type bridge struct {
	addr   string
	srv    *http.Server
	errc   chan error
	cancel context.CancelFunc
	onStop func()
}

func start(ctx context.Context, cfg config.Config, p jobs.Printer) (*bridge, error) {
	ctx, cancel := context.WithCancel(ctx)
	q := jobs.NewQueue(p, cfg.SpoolDir, cfg.JobTimeout)
	q.Start(ctx)
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		cancel()
		return nil, err
	}
	b := &bridge{addr: ln.Addr().String(), cancel: cancel, errc: make(chan error, 1),
		srv: &http.Server{Handler: ipp.NewServer(cfg, q, p)}}
	go func() { b.errc <- b.srv.Serve(ln) }()
	return b, nil
}

func (b *bridge) wait() error {
	err := <-b.errc
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (b *bridge) stop() {
	if b.onStop != nil {
		b.onStop()
	}
	b.srv.Close()
	b.cancel()
}
