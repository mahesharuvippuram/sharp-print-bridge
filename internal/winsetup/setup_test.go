package winsetup

import (
	"errors"
	"strings"
	"testing"
)

// fakeRunner answers scripts by substring; records every script run.
type fakeRunner struct {
	rules []rule
	ran   []string
}

type rule struct {
	contains string
	out      string
	err      error
}

func (f *fakeRunner) PowerShell(script string) (string, error) {
	f.ran = append(f.ran, script)
	for _, r := range f.rules {
		if strings.Contains(script, r.contains) {
			return r.out, r.err
		}
	}
	return "", nil
}

func (f *fakeRunner) ranContaining(s string) int {
	n := 0
	for _, x := range f.ran {
		if strings.Contains(x, s) {
			n++
		}
	}
	return n
}

var target = Target{Host: "printpc", Share: "SharpOffice"}

var (
	reachable   = rule{"Test-NetConnection printpc -Port 445", "True", nil}
	unreachable = rule{"Test-NetConnection printpc -Port 445", "False", nil}
	present     = rule{`Get-Printer -Name '\\printpc\SharpOffice'`, `{"Name":"x"}`, nil}
	absent      = rule{`Get-Printer -Name '\\printpc\SharpOffice'`, "", errors.New("No MSFT_Printer objects found")}
)

func TestCheckUnreachable(t *testing.T) {
	if s := Check(&fakeRunner{rules: []rule{unreachable, present}}, target); s != Unreachable {
		t.Fatalf("got %v", s)
	}
}

func TestCheckReady(t *testing.T) {
	if s := Check(&fakeRunner{rules: []rule{reachable, present}}, target); s != Ready {
		t.Fatalf("got %v", s)
	}
}

func TestCheckMissing(t *testing.T) {
	if s := Check(&fakeRunner{rules: []rule{reachable, absent}}, target); s != Missing {
		t.Fatalf("got %v", s)
	}
}

func TestConnectRunsAddPrinter(t *testing.T) {
	f := &fakeRunner{rules: []rule{reachable, absent}}
	if err := Connect(f, target); err != nil {
		t.Fatal(err)
	}
	if f.ranContaining(`Add-Printer -ConnectionName '\\printpc\SharpOffice'`) != 1 {
		t.Fatalf("ran %q", f.ran)
	}
}

func TestConnectAccessDenied(t *testing.T) {
	for _, msg := range []string{"Access is denied.", "error 0x00000005", "HRESULT 0x80070005", "Operation failed with error 0x00000bcb", "HRESULT 0x80070BCB"} {
		f := &fakeRunner{rules: []rule{reachable, absent, {"Add-Printer", "", errors.New(msg)}}}
		if err := Connect(f, target); !errors.Is(err, ErrNeedsElevation) {
			t.Fatalf("%q: got %v", msg, err)
		}
	}
}

func TestConnectOtherErrorPassesThrough(t *testing.T) {
	f := &fakeRunner{rules: []rule{reachable, absent, {"Add-Printer", "", errors.New("The printer name is invalid")}}}
	err := Connect(f, target)
	if err == nil || errors.Is(err, ErrNeedsElevation) || !strings.Contains(err.Error(), "printer name is invalid") {
		t.Fatalf("got %v", err)
	}
}

func TestConnectIdempotent(t *testing.T) {
	f := &fakeRunner{rules: []rule{reachable, present}}
	if err := Connect(f, target); err != nil {
		t.Fatal(err)
	}
	if f.ranContaining("Add-Printer") != 0 {
		t.Fatal("Add-Printer ran although printer is present")
	}
}

func TestConnectUnreachable(t *testing.T) {
	f := &fakeRunner{rules: []rule{unreachable}}
	if err := Connect(f, target); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
}

func TestSetDefault(t *testing.T) {
	f := &fakeRunner{}
	if err := SetDefault(f, target); err != nil {
		t.Fatal(err)
	}
	if f.ranContaining(`SetDefaultPrinter('\\printpc\SharpOffice')`) != 1 {
		t.Fatalf("ran %q", f.ran)
	}
}

func TestDiscoverReadsShareFromBridge(t *testing.T) {
	f := &fakeRunner{rules: []rule{{"Invoke-RestMethod -Uri 'http://printpc:631/info.json'", `{"name":"Sharp AR-6020D","share_name":"SharpOffice","ready":true}`, nil}}}
	got, err := Discover(f, "printpc")
	if err != nil || got != target {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestDiscoverUnreachable(t *testing.T) {
	f := &fakeRunner{rules: []rule{{"Invoke-RestMethod", "", errors.New("Unable to connect to the remote server")}}}
	if _, err := Discover(f, "printpc"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
}

func TestDiscoverNotShared(t *testing.T) {
	f := &fakeRunner{rules: []rule{{"Invoke-RestMethod", `{"name":"Sharp AR-6020D","share_name":""}`, nil}}}
	if _, err := Discover(f, "printpc"); !errors.Is(err, ErrNotShared) {
		t.Fatalf("got %v", err)
	}
}

func TestValidHost(t *testing.T) {
	for _, h := range []string{"printpc", "PRINT-PC.local", "192.168.1.20"} {
		if !ValidHost(h) {
			t.Errorf("%q should be valid", h)
		}
	}
	for _, h := range []string{"", " ", "a b", "x'; Remove-Item C:\\", `\\pc\share`, "pc:631"} {
		if ValidHost(h) {
			t.Errorf("%q should be invalid", h)
		}
	}
}

func TestSaveLoadHost(t *testing.T) {
	dir := t.TempDir()
	if h := LoadHost(dir); h != "" {
		t.Fatalf("empty dir gave %q", h)
	}
	if err := SaveHost(dir, "printpc"); err != nil {
		t.Fatal(err)
	}
	if h := LoadHost(dir); h != "printpc" {
		t.Fatalf("got %q", h)
	}
}

func TestUnreachableMessageNamesHost(t *testing.T) {
	if got := UnreachableMessage("printpc"); got != "Printer PC printpc is off or not reachable" {
		t.Fatalf("got %q", got)
	}
}

var noBridge = rule{"Invoke-RestMethod", "", errors.New("The remote server returned an error: (404) Not Found.")}

func TestDiscoverFallsBackToWindowsShares(t *testing.T) {
	f := &fakeRunner{rules: []rule{noBridge,
		{"Get-Printer -ComputerName 'printpc'", `[{"Name":"Microsoft Print to PDF","DriverName":"Microsoft Print To PDF","Shared":false,"ShareName":""},{"Name":"SHARP AR-6020D","DriverName":"SHARP AR-6020D SPLC","Shared":true,"ShareName":"SharpOffice"}]`, nil}}}
	got, err := Discover(f, "printpc")
	if err != nil || got != target {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestDiscoverFallbackIgnoresUnsharedSharp(t *testing.T) {
	f := &fakeRunner{rules: []rule{noBridge,
		{"Get-Printer -ComputerName", `{"Name":"SHARP AR-6020D","DriverName":"SHARP AR-6020D SPLC","Shared":false,"ShareName":""}`, nil}}}
	if _, err := Discover(f, "printpc"); !errors.Is(err, ErrNotShared) {
		t.Fatalf("got %v", err)
	}
}

func TestDiscoverFallbackFailsUnreachable(t *testing.T) {
	f := &fakeRunner{rules: []rule{noBridge,
		{"Get-Printer -ComputerName", "", errors.New("The spooler service is not reachable")}}}
	if _, err := Discover(f, "printpc"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
}
