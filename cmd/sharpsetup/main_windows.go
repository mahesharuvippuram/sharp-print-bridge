//go:build windows

// Command SharpPrinterSetup adds the shared Sharp AR-6020D to this user's
// printers (installing the driver the first time) or confirms it is ready.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"sharpbridge/internal/winsetup"
)

const (
	title = "Sharp Printer Setup"

	mbOK          = 0x0
	mbYesNo       = 0x4
	mbRetryCancel = 0x5
	iconError     = 0x10
	iconQuestion  = 0x20
	iconWarning   = 0x30
	iconInfo      = 0x40
	idYes         = 6
	idRetry       = 4

	createNoWindow = 0x08000000
)

type psRunner struct{}

func (psRunner) PowerShell(script string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return string(out), fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func box(text string, flags uint32) int32 {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(title)
	r, _ := windows.MessageBox(0, t, c, flags)
	return r
}

func main() {
	r := psRunner{}
	args := parseArgs(os.Args[1:])
	if args.connect {
		t := winsetup.Target{Host: args.host, Share: args.share}
		if winsetup.ValidHost(t.Host) && t.Share != "" {
			connect(r, t, true)
		}
		return
	}
	dir := configDir()
	host := args.host
	if host == "" {
		host = winsetup.LoadHost(dir)
	}
	for {
		if host == "" {
			if host = askHost(r, ""); host == "" {
				return
			}
		}
		t, err := winsetup.Discover(r, host)
		switch {
		case errors.Is(err, winsetup.ErrNotShared):
			box("The print PC "+host+" is running the print bridge, but the Sharp printer is not shared there.\n\nOn that PC open Printer properties > Sharing, tick \"Share this printer\", then try again.", mbOK|iconWarning)
			return
		case err != nil:
			if box(winsetup.UnreachableMessage(host)+".\n\nMake sure it is on and running the Sharp print bridge, then click Retry.\nClick Cancel to enter a different PC.", mbRetryCancel|iconWarning) == idRetry {
				continue
			}
			if host = askHost(r, host); host == "" {
				return
			}
			continue
		}
		winsetup.SaveHost(dir, host)
		if run(r, t) {
			continue
		}
		return
	}
}

// run handles one found print PC. It returns true to retry discovery.
func run(r winsetup.Runner, t winsetup.Target) bool {
	switch winsetup.Check(r, t) {
	case winsetup.Ready:
		box("Ready to print\n\nThe Sharp printer "+t.ConnectionName()+" is in your printer list.", mbOK|iconInfo)
	case winsetup.Unreachable:
		return box(winsetup.UnreachableMessage(t.Host)+".\n\nTurn it on, then click Retry.", mbRetryCancel|iconWarning) == idRetry
	case winsetup.Missing:
		if box("The Sharp printer is not set up on this computer.\n\nConnect printer?", mbYesNo|iconQuestion) == idYes {
			connect(r, t, false)
		}
	}
	return false
}

type cliArgs struct {
	connect     bool
	host, share string
}

func parseArgs(a []string) cliArgs {
	var c cliArgs
	for i := 0; i < len(a); i++ {
		switch a[i] {
		case "--connect":
			c.connect = true
		case "--host":
			if i+1 < len(a) && winsetup.ValidHost(a[i+1]) {
				c.host = a[i+1]
				i++
			}
		case "--share":
			if i+1 < len(a) {
				c.share = a[i+1]
				i++
			}
		}
	}
	return c
}

func configDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "SharpPrinterSetup")
}

// askHost shows an input box for the print PC's name; "" means cancelled.
func askHost(r winsetup.Runner, initial string) string {
	for {
		out, err := r.PowerShell(fmt.Sprintf("Add-Type -AssemblyName Microsoft.VisualBasic; "+
			"[Microsoft.VisualBasic.Interaction]::InputBox('Enter the name or IP address of the PC the Sharp printer is connected to (for example PRINT-PC or 192.168.1.20):', '%s', '%s')",
			title, initial))
		h := strings.TrimSpace(out)
		if err != nil || h == "" {
			return ""
		}
		h = strings.TrimPrefix(h, `\\`)
		if winsetup.ValidHost(h) {
			return h
		}
		box("\""+h+"\" is not a computer name or IP address. Type just the name, like PRINT-PC.", mbOK|iconWarning)
		initial = ""
	}
}

func connect(r winsetup.Runner, t winsetup.Target, elevatedRun bool) {
	err := winsetup.Connect(r, t)
	if errors.Is(err, winsetup.ErrNeedsElevation) && !elevatedRun {
		if err := relaunchElevated(t); err != nil {
			box("Windows needs administrator approval to install the Sharp driver, and it was not given.\n\nOpen Sharp Printer Setup again and click Yes when Windows asks.", mbOK|iconWarning)
		}
		return
	}
	if err != nil {
		box(err.Error(), mbOK|iconError)
		return
	}
	if winsetup.Check(r, t) != winsetup.Ready {
		box("The Sharp printer was added but is not showing yet. Open Sharp Printer Setup again in a minute.", mbOK|iconWarning)
		return
	}
	if box("Ready to print\n\nMake the Sharp your default printer?", mbYesNo|iconQuestion) == idYes {
		if err := winsetup.SetDefault(r, t); err != nil {
			box("Could not set the default printer: "+err.Error(), mbOK|iconWarning)
		}
	}
}

// relaunchElevated reruns this exe with --connect via a UAC prompt. For an
// admin user the elevated run is the same account, so the printer lands in
// their own printer list.
func relaunchElevated(t winsetup.Target) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	args, _ := windows.UTF16PtrFromString(fmt.Sprintf(`--connect --host %s --share "%s"`, t.Host, strings.ReplaceAll(t.Share, `"`, "")))
	return windows.ShellExecute(0, verb, file, args, nil, windows.SW_SHOWNORMAL)
}
