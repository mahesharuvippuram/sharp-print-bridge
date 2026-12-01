// Package winprint prints PDFs through the Sharp's Windows driver using SumatraPDF.
package winprint

import (
	"encoding/json"
	"fmt"

	"sharpbridge/internal/jobs"
	"sharpbridge/internal/state"
)

var paperNames = map[string]string{
	"iso_a4_210x297mm":   "A4",
	"iso_a3_297x420mm":   "A3",
	"na_letter_8.5x11in": "letter",
	"na_legal_8.5x14in":  "legal",
	"iso_a5_148x210mm":   "A5",
	"iso_b5_176x250mm":   "B5",
	"jis_b4_257x364mm":   "B4",
}

// PaperName maps an IPP media keyword to SumatraPDF's paper= value (A4 if unknown).
func PaperName(media string) string {
	if p, ok := paperNames[media]; ok {
		return p
	}
	return "A4"
}

// SumatraArgs builds the SumatraPDF command line for one job.
func SumatraArgs(printer, pdfPath string, o jobs.PrintOptions) []string {
	copies := o.Copies
	if copies < 1 {
		copies = 1
	}
	sides := "simplex"
	switch o.Sides {
	case "two-sided-long-edge":
		sides = "duplexlong"
	case "two-sided-short-edge":
		sides = "duplexshort"
	}
	settings := fmt.Sprintf("%dx,%s,paper=%s,monochrome", copies, sides, PaperName(o.Media))
	return []string{"-print-to", printer, "-print-settings", settings, "-silent", "-exit-when-done", pdfPath}
}

// Windows MSFT_Printer.PrinterStatus values that mean the printer cannot print.
var stoppedReasons = map[int]string{
	1: "paused",
	2: "other-error",
	4: "media-jam-error",
	5: "media-empty-error",
	7: "media-needed-error",
	8: "offline-report",
}

// ParseStatus reads `Get-Printer | Select PrinterStatus,WorkOffline,JobCount | ConvertTo-Json`.
// Output it cannot parse is treated as idle so status lookups never block printing.
func ParseStatus(psJSON []byte) state.PrinterState {
	var s struct {
		PrinterStatus int
		WorkOffline   bool
		JobCount      int
	}
	if err := json.Unmarshal(psJSON, &s); err != nil {
		return state.PrinterState{Idle: true}
	}
	reason := stoppedReasons[s.PrinterStatus]
	if s.WorkOffline {
		reason = "offline-report"
	}
	if reason != "" {
		return state.PrinterState{Stopped: true, Reasons: []string{reason}, Message: jobs.OfflineMessage}
	}
	return state.PrinterState{Idle: true}
}
