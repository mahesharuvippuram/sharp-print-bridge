package ipp

import (
	"testing"

	"github.com/OpenPrinting/goipp"
	"sharpbridge/internal/config"
	"sharpbridge/internal/state"
)

const testURI = "ipp://printpc.local:631/ipp/print"

func testCfg() config.Config {
	c := config.Default()
	c.Hostname = "PRINTPC"
	return c
}

func find(a goipp.Attributes, name string) (goipp.Attribute, bool) {
	for _, x := range a {
		if x.Name == name {
			return x, true
		}
	}
	return goipp.Attribute{}, false
}

func first(t *testing.T, a goipp.Attributes, name string) string {
	t.Helper()
	x, ok := find(a, name)
	if !ok || len(x.Values) == 0 {
		t.Fatalf("missing %s", name)
	}
	return x.Values[0].V.String()
}

func values(a goipp.Attributes, name string) []string {
	x, _ := find(a, name)
	var out []string
	for _, v := range x.Values {
		out = append(out, v.V.String())
	}
	return out
}

func TestPrinterAttrsRequired(t *testing.T) {
	a := PrinterAttrs(testCfg(), testURI, state.PrinterState{Idle: true})
	required := []string{"printer-uri-supported", "uri-security-supported", "uri-authentication-supported", "printer-name", "printer-state", "printer-state-reasons", "ipp-versions-supported", "operations-supported", "charset-configured", "charset-supported", "natural-language-configured", "generated-natural-language-supported", "document-format-default", "document-format-supported", "printer-is-accepting-jobs", "queued-job-count", "pdl-override-supported", "printer-up-time", "compression-supported", "media-supported", "media-default", "media-ready", "media-col-database", "media-col-default", "media-col-ready", "sides-supported", "sides-default", "copies-supported", "copies-default", "color-supported", "print-color-mode-supported", "print-color-mode-default", "printer-resolution-supported", "printer-resolution-default", "print-quality-supported", "printer-make-and-model", "printer-uuid", "multiple-document-jobs-supported", "job-creation-attributes-supported", "printer-info", "printer-location", "printer-more-info"}
	for _, n := range required {
		if _, ok := find(a, n); !ok {
			t.Errorf("missing %s", n)
		}
	}
	checks := map[string]string{
		"uri-security-supported":           "none",
		"uri-authentication-supported":     "none",
		"document-format-default":          "application/pdf",
		"compression-supported":            "none",
		"color-supported":                  "false",
		"print-color-mode-default":         "monochrome",
		"multiple-document-jobs-supported": "false",
		"printer-name":                     "Sharp AR-6020D",
		"printer-make-and-model":           "Sharp AR-6020D",
		"media-default":                    "iso_a4_210x297mm",
		"sides-default":                    "one-sided",
		"printer-state":                    "3",
		"printer-location":                 "Shared from PRINTPC",
		"printer-more-info":                "http://printpc.local:631/",
	}
	for n, want := range checks {
		if got := first(t, a, n); got != want {
			t.Errorf("%s = %q, want %q", n, got, want)
		}
	}
	if v := values(a, "ipp-versions-supported"); len(v) != 2 || v[0] != "1.1" || v[1] != "2.0" {
		t.Errorf("ipp-versions-supported = %v", v)
	}
	if v := values(a, "media-supported"); len(v) != 7 {
		t.Errorf("media-supported = %v", v)
	}
	if v := values(a, "sides-supported"); len(v) != 3 {
		t.Errorf("sides-supported = %v", v)
	}
}

func TestPrinterAttrsMediaColA4(t *testing.T) {
	a := PrinterAttrs(testCfg(), testURI, state.PrinterState{Idle: true})
	x, _ := find(a, "media-col-default")
	col := goipp.Attributes(x.Values[0].V.(goipp.Collection))
	size, _ := find(col, "media-size")
	sz := goipp.Attributes(size.Values[0].V.(goipp.Collection))
	if first(t, sz, "x-dimension") != "21000" || first(t, sz, "y-dimension") != "29700" {
		t.Fatalf("media-size = %v", sz)
	}
	for _, m := range []string{"media-top-margin", "media-bottom-margin", "media-left-margin", "media-right-margin"} {
		if first(t, col, m) != "0" {
			t.Errorf("%s not 0", m)
		}
	}
}

func TestPrinterAttrsStopped(t *testing.T) {
	a := PrinterAttrs(testCfg(), testURI, state.PrinterState{Stopped: true, Reasons: []string{"media-empty-error"}})
	if first(t, a, "printer-state") != "5" {
		t.Fatal("want state 5")
	}
	if v := values(a, "printer-state-reasons"); len(v) != 1 || v[0] != "media-empty-error" {
		t.Fatalf("reasons = %v", v)
	}
}

func TestPrinterUUIDStableAcrossAddresses(t *testing.T) {
	a := PrinterAttrs(testCfg(), "ipp://printpc.local:631/ipp/print", state.PrinterState{Idle: true})
	b := PrinterAttrs(testCfg(), "ipp://192.168.1.20:631/ipp/print", state.PrinterState{Idle: true})
	if first(t, a, "printer-uuid") != first(t, b, "printer-uuid") {
		t.Fatal("UUID must not depend on how the client addressed the bridge")
	}
}
