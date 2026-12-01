//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/kardianos/service"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
	"gopkg.in/natefinch/lumberjack.v2"

	"sharpbridge/internal/config"
	"sharpbridge/internal/dnssd"
	"sharpbridge/internal/install"
	"sharpbridge/internal/ipp"
	"sharpbridge/internal/jobs"
	"sharpbridge/internal/winprint"
)

const (
	serviceName = "SharpBridge"
	installDir  = `C:\Program Files\SharpBridge`
)

func newPrinter(cfg config.Config) (jobs.Printer, error) { return winprint.New(cfg) }

func serviceConfig(exe string) *service.Config {
	return &service.Config{
		Name:         serviceName,
		DisplayName:  "Sharp AR-6020D Print Bridge",
		Description:  "Lets Macs print to the Sharp AR-6020D through this PC (IPP on port 631).",
		Executable:   exe,
		Dependencies: []string{"Spooler"},
		Option: service.KeyValue{
			"StartType":              "automatic",
			"OnFailure":              "restart",
			"OnFailureDelayDuration": "10s",
			"OnFailureResetPeriod":   86400,
			"DelayedAutoStart":       true,
		},
	}
}

func platformMain(args []string) error {
	if len(args) == 0 {
		if service.Interactive() {
			return errors.New("usage: sharpbridge install | uninstall | run (run install from an Administrator prompt)")
		}
		s, err := service.New(&program{}, serviceConfig(""))
		if err != nil {
			return err
		}
		return s.Run()
	}
	switch args[0] {
	case "install":
		return cmdInstall()
	case "uninstall":
		return cmdUninstall()
	}
	return fmt.Errorf("unknown command %q; use install, uninstall or run", args[0])
}

// program is the service body.
type program struct{ b *bridge }

func (p *program) Start(service.Service) error {
	cfg, err := config.Load(defaultConfigPath())
	if err != nil {
		return err
	}
	os.MkdirAll(cfg.LogDir, 0o755)
	log.SetOutput(&lumberjack.Logger{Filename: filepath.Join(cfg.LogDir, "sharpbridge.log"), MaxSize: 10, MaxBackups: 5})
	if n, err := install.CleanSpool(cfg.SpoolDir); err != nil {
		log.Printf("spool cleanup: %v", err)
	} else if n > 0 {
		log.Printf("removed %d leftover spool files", n)
	}
	// The spooler may not be ready at boot: keep the service up and keep
	// looking for the Sharp in the background.
	rp := jobs.NewRetryPrinter(func() (jobs.Printer, error) { return winprint.New(cfg) }, 30*time.Second, log.Printf)
	rp.Start(context.Background())
	cfg.Hostname, _ = os.Hostname()
	b, err := start(context.Background(), cfg, loggingPrinter{rp})
	if err != nil {
		log.Printf("listen failed: %v", err)
		return err
	}
	p.b = b
	stopAdvert, err := dnssd.Register(cfg, ipp.PrinterUUID(cfg.AdvertisedName, cfg.Hostname))
	if err != nil {
		log.Printf("Bonjour advertising unavailable (Macs still work by IP): %v", err)
		stopAdvert = func() {}
	}
	b.onStop = stopAdvert
	log.Printf("bridge started on port %d", cfg.Port)
	go func() {
		if err := b.wait(); err != nil {
			log.Printf("server stopped: %v", err)
		}
	}()
	return nil
}

func (p *program) Stop(service.Service) error {
	if p.b != nil {
		p.b.stop()
	}
	log.Printf("bridge stopped")
	return nil
}

// loggingPrinter records every job in the service log.
type loggingPrinter struct{ jobs.Printer }

func (l loggingPrinter) Print(ctx context.Context, path string, o jobs.PrintOptions) error {
	start := time.Now()
	log.Printf("job %q from %q: media=%s sides=%s copies=%d", o.JobName, o.User, o.Media, o.Sides, o.Copies)
	err := l.Printer.Print(ctx, path, o)
	if err != nil {
		log.Printf("job %q failed after %s: %v", o.JobName, time.Since(start).Round(time.Second), err)
	} else {
		log.Printf("job %q sent to Windows spooler in %s", o.JobName, time.Since(start).Round(time.Second))
	}
	return err
}

func elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

func cmdInstall() error {
	if !elevated() {
		return errors.New("Run as Administrator: right-click Command Prompt > Run as administrator, then run: sharpbridge.exe install")
	}
	srcExe, err := os.Executable()
	if err != nil {
		return err
	}
	srcDir := filepath.Dir(srcExe)
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return err
	}
	dstExe := filepath.Join(installDir, "sharpbridge.exe")

	// Stop and remove any previous install so re-running is safe.
	if old, err := service.New(&program{}, serviceConfig(dstExe)); err == nil {
		old.Stop()
		old.Uninstall()
		time.Sleep(2 * time.Second)
	}
	if !samePath(srcExe, dstExe) {
		if err := copyFile(srcExe, dstExe); err != nil {
			return fmt.Errorf("copy sharpbridge.exe: %w", err)
		}
	}
	srcSumatra := filepath.Join(srcDir, "SumatraPDF.exe")
	dstSumatra := filepath.Join(installDir, "SumatraPDF.exe")
	if !samePath(srcSumatra, dstSumatra) {
		if err := copyFile(srcSumatra, dstSumatra); err != nil {
			return fmt.Errorf("copy SumatraPDF.exe (it must sit next to sharpbridge.exe): %w", err)
		}
	}
	cfgPath := filepath.Join(installDir, "sharpbridge.json")
	if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
		b, _ := config.DefaultJSON()
		if err := os.WriteFile(cfgPath, b, 0o644); err != nil {
			return err
		}
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	for _, d := range []string{cfg.LogDir, cfg.SpoolDir} {
		os.MkdirAll(d, 0o755)
	}
	pr, err := winprint.New(config.Config{WindowsPrinter: cfg.WindowsPrinter, ShareName: cfg.ShareName, SumatraPath: dstSumatra})
	if err != nil {
		return err
	}

	s, err := service.New(&program{}, serviceConfig(dstExe))
	if err != nil {
		return err
	}
	if err := s.Install(); err != nil {
		return fmt.Errorf("register service: %w", err)
	}
	if err := restartOnAnyFailure(); err != nil {
		fmt.Printf("warning: could not set restart-on-failure: %v\n", err)
	}
	netsh(install.FirewallDeleteArgs()) // ignore "no rule" on first install
	if err := netsh(install.FirewallAddArgs(cfg.Port)); err != nil {
		return fmt.Errorf("firewall rule: %w", err)
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("start service (see %s): %w", cfg.LogDir, err)
	}
	fmt.Printf("Sharp printer found: %q\n", pr.(interface{ Name() string }).Name())
	host, _ := os.Hostname()
	if sn := pr.(interface{ ShareName() string }).ShareName(); sn != "" {
		fmt.Printf("Windows share: \\\\%s\\%s\n", host, sn)
	} else {
		fmt.Println("Note: the printer is not shared, so Windows PCs cannot use it. Share it in Printer properties > Sharing.")
	}
	fmt.Printf("Bridge running at %s\n", uriFor(host, cfg.Port))
	fmt.Printf("Status page: http://%s:%d/   Logs: %s\n", host, cfg.Port, cfg.LogDir)
	return nil
}

func cmdUninstall() error {
	if !elevated() {
		return errors.New("Run as Administrator, then run: sharpbridge.exe uninstall")
	}
	s, err := service.New(&program{}, serviceConfig(filepath.Join(installDir, "sharpbridge.exe")))
	if err != nil {
		return err
	}
	s.Stop()
	if err := s.Uninstall(); err != nil {
		fmt.Printf("service: %v\n", err)
	}
	netsh(install.FirewallDeleteArgs())
	time.Sleep(2 * time.Second)
	for _, f := range []string{"SumatraPDF.exe", "sharpbridge.json"} {
		os.Remove(filepath.Join(installDir, f))
	}
	// The running exe may be the installed one; schedule its folder for removal.
	exe := filepath.Join(installDir, "sharpbridge.exe")
	if err := os.Remove(exe); err == nil {
		os.Remove(installDir)
	} else {
		fmt.Printf("Delete %s manually after this window closes.\n", installDir)
	}
	fmt.Println("SharpBridge removed. Logs are kept in C:\\ProgramData\\SharpBridge.")
	return nil
}

// restartOnAnyFailure makes Windows apply the restart recovery action even
// when the service stops with an error exit code rather than crashing.
func restartOnAnyFailure() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.SetRecoveryActionsOnNonCrashFailures(true)
}

func netsh(args []string) error {
	cmd := exec.Command("netsh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

func samePath(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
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
	return out.Close()
}
