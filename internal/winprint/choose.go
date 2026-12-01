package winprint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"sharpbridge/internal/config"
)

// WinPrinter is one entry from Get-Printer.
type WinPrinter struct {
	Name       string
	DriverName string
	Shared     bool
	ShareName  string
}

// ModelHint identifies the printer when nothing is configured.
const ModelHint = "AR-6020"

// ParsePrinters reads `Get-Printer | Select Name,DriverName,Shared,ShareName | ConvertTo-Json`.
func ParsePrinters(b []byte) []WinPrinter {
	b = bytes.TrimSpace(b)
	var many []WinPrinter
	if json.Unmarshal(b, &many) == nil {
		return many
	}
	var one WinPrinter
	if json.Unmarshal(b, &one) == nil && one.Name != "" {
		return []WinPrinter{one}
	}
	return nil
}

// ChoosePrinter picks the Windows queue to print to: cfg.WindowsPrinter if
// set, else the printer shared as cfg.ShareName, else the only queue whose
// name or driver mentions the Sharp AR-6020.
func ChoosePrinter(list []WinPrinter, cfg config.Config) (WinPrinter, error) {
	if cfg.WindowsPrinter != "" {
		for _, p := range list {
			if strings.EqualFold(p.Name, cfg.WindowsPrinter) {
				return p, nil
			}
		}
		return WinPrinter{}, fmt.Errorf("no Windows printer named %q. Printers on this PC: %s", cfg.WindowsPrinter, names(list))
	}
	if cfg.ShareName != "" {
		for _, p := range list {
			if strings.EqualFold(p.ShareName, cfg.ShareName) {
				return p, nil
			}
		}
		return WinPrinter{}, fmt.Errorf("no Windows printer is shared as %q. Printers on this PC: %s", cfg.ShareName, names(list))
	}
	var found []WinPrinter
	for _, p := range list {
		if strings.Contains(strings.ToUpper(p.Name+" "+p.DriverName), ModelHint) {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return WinPrinter{}, fmt.Errorf("no Sharp AR-6020 printer found. Set \"windows_printer\" in sharpbridge.json to one of: %s", names(list))
	}
	return WinPrinter{}, fmt.Errorf("several Sharp printers found (%s). Set \"windows_printer\" in sharpbridge.json to the one to use", names(found))
}

func names(list []WinPrinter) string {
	var n []string
	for _, p := range list {
		n = append(n, fmt.Sprintf("%q", p.Name))
	}
	if len(n) == 0 {
		return "(none)"
	}
	return strings.Join(n, ", ")
}
