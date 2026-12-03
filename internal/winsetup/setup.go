// Package winsetup is the logic behind SharpPrinterSetup.exe: find the print
// PC's shared Sharp, check whether it is in this user's printer list and
// connect it if not.
package winsetup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"sharpbridge/internal/config"
	"sharpbridge/internal/winprint"
)

// BridgePort is where the print bridge serves /info.json.
const BridgePort = 631

// Runner runs a PowerShell script and returns its stdout.
type Runner interface {
	PowerShell(script string) (stdout string, err error)
}

// Target is the print PC and the Windows share name of the Sharp on it.
type Target struct {
	Host  string
	Share string
}

// ConnectionName is the UNC path Windows uses for the shared printer.
func (t Target) ConnectionName() string { return `\\` + t.Host + `\` + t.Share }

type Status int

const (
	Ready Status = iota
	Missing
	Unreachable
)

func (s Status) String() string {
	return [...]string{"Ready", "Missing", "Unreachable"}[s]
}

var (
	ErrNeedsElevation = errors.New("administrator approval needed to install the printer driver")
	ErrUnreachable    = errors.New("print PC is off or not reachable")
	ErrNotShared      = errors.New("the Sharp printer is not shared on the print PC; share it in Printer properties > Sharing")
)

// UnreachableMessage is the user-facing text for an unreachable print PC.
func UnreachableMessage(host string) string {
	return fmt.Sprintf("Printer PC %s is off or not reachable", host)
}

var hostRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)

// ValidHost accepts a plain computer name, DNS name or IPv4 address. It also
// keeps user input out of PowerShell quoting.
func ValidHost(h string) bool { return len(h) <= 253 && hostRE.MatchString(h) }

// Discover asks the bridge on host for the Sharp's share name.
func Discover(r Runner, host string) (Target, error) {
	if !ValidHost(host) {
		return Target{}, fmt.Errorf("%q is not a valid computer name or address", host)
	}
	out, err := r.PowerShell(fmt.Sprintf(
		"Invoke-RestMethod -Uri 'http://%s:%d/info.json' -TimeoutSec 8 | ConvertTo-Json -Compress", host, BridgePort))
	if err != nil {
		// No answer from the bridge (older version, or not running): ask
		// Windows on the print PC for its shared printers instead.
		return discoverShare(r, host, err)
	}
	var info struct {
		ShareName string `json:"share_name"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &info); err != nil {
		return discoverShare(r, host, fmt.Errorf("unexpected reply from %s", host))
	}
	if info.ShareName == "" {
		return Target{}, ErrNotShared
	}
	return Target{Host: host, Share: info.ShareName}, nil
}

// discoverShare finds the shared Sharp through the print PC's spooler.
// bridgeErr is reported if that fails too.
func discoverShare(r Runner, host string, bridgeErr error) (Target, error) {
	out, err := r.PowerShell(fmt.Sprintf(
		"Get-Printer -ComputerName '%s' -ErrorAction Stop | Select-Object Name,DriverName,Shared,ShareName | ConvertTo-Json -Compress", host))
	if err != nil {
		return Target{}, fmt.Errorf("%w: %v; %v", ErrUnreachable, bridgeErr, err)
	}
	list := winprint.ParsePrinters([]byte(out))
	if len(list) == 0 {
		return Target{}, fmt.Errorf("%w: %v; no printers listed on %s", ErrUnreachable, bridgeErr, host)
	}
	var shared []winprint.WinPrinter
	for _, p := range list {
		if p.Shared && p.ShareName != "" {
			shared = append(shared, p)
		}
	}
	p, err := winprint.ChoosePrinter(shared, config.Config{})
	if err != nil {
		return Target{}, fmt.Errorf("%w: %v", ErrNotShared, err)
	}
	return Target{Host: host, Share: p.ShareName}, nil
}

func isReachable(r Runner, t Target) bool {
	out, err := r.PowerShell("Test-NetConnection " + t.Host + " -Port 445 -InformationLevel Quiet -WarningAction SilentlyContinue")
	return err == nil && strings.EqualFold(strings.TrimSpace(out), "True")
}

func isPresent(r Runner, t Target) bool {
	_, err := r.PowerShell(fmt.Sprintf("Get-Printer -Name '%s' -ErrorAction Stop | ConvertTo-Json -Compress", t.ConnectionName()))
	return err == nil
}

// Check reports whether the shared Sharp is usable from this computer.
func Check(r Runner, t Target) Status {
	if !isReachable(r, t) {
		return Unreachable
	}
	if isPresent(r, t) {
		return Ready
	}
	return Missing
}

// Connect adds the shared Sharp to this user's printers; Windows downloads
// the driver from the print PC the first time. Safe to call when present.
func Connect(r Runner, t Target) error {
	if !isReachable(r, t) {
		return ErrUnreachable
	}
	if isPresent(r, t) {
		return nil
	}
	_, err := r.PowerShell(fmt.Sprintf("Add-Printer -ConnectionName '%s' -ErrorAction Stop", t.ConnectionName()))
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	// 0x...bcb = ERROR_PRINTER_DRIVER_DOWNLOAD_NEEDED (Point-and-Print hardening).
	for _, s := range []string{"access is denied", "0x00000005", "0x80070005", "0x00000bcb", "0x80070bcb"} {
		if strings.Contains(msg, s) {
			return ErrNeedsElevation
		}
	}
	return fmt.Errorf("could not add the Sharp printer: %w", err)
}

// SetDefault makes the Sharp this user's default printer.
func SetDefault(r Runner, t Target) error {
	_, err := r.PowerShell(fmt.Sprintf("(New-Object -ComObject WScript.Network).SetDefaultPrinter('%s')", t.ConnectionName()))
	return err
}

const hostFile = "print-pc.txt"

// LoadHost returns the remembered print PC name, or "".
func LoadHost(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, hostFile))
	if err != nil {
		return ""
	}
	h := strings.TrimSpace(string(b))
	if !ValidHost(h) {
		return ""
	}
	return h
}

// SaveHost remembers the print PC name in dir.
func SaveHost(dir, host string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, hostFile), []byte(host+"\n"), 0o644)
}
