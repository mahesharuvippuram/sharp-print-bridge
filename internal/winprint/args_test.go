package winprint

import (
	"reflect"
	"testing"

	"sharpbridge/internal/jobs"
	"sharpbridge/internal/state"
)

func TestArgsBasic(t *testing.T) {
	got := SumatraArgs("Sharp", `C:\s\job-1.pdf`, jobs.PrintOptions{Media: "iso_a4_210x297mm", Sides: "one-sided", Copies: 1})
	want := []string{"-print-to", "Sharp", "-print-settings", "1x,simplex,paper=A4,monochrome", "-silent", "-exit-when-done", `C:\s\job-1.pdf`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestArgsDuplexCopies(t *testing.T) {
	got := SumatraArgs("Sharp", "j.pdf", jobs.PrintOptions{Media: "iso_a3_297x420mm", Sides: "two-sided-long-edge", Copies: 3})
	if got[3] != "3x,duplexlong,paper=A3,monochrome" {
		t.Fatalf("settings %q", got[3])
	}
}

func TestShortEdge(t *testing.T) {
	got := SumatraArgs("Sharp", "j.pdf", jobs.PrintOptions{Media: "iso_a4_210x297mm", Sides: "two-sided-short-edge", Copies: 1})
	if got[3] != "1x,duplexshort,paper=A4,monochrome" {
		t.Fatalf("settings %q", got[3])
	}
}

func TestZeroCopiesMeansOne(t *testing.T) {
	got := SumatraArgs("Sharp", "j.pdf", jobs.PrintOptions{})
	if got[3] != "1x,simplex,paper=A4,monochrome" {
		t.Fatalf("settings %q", got[3])
	}
}

func TestPaperNames(t *testing.T) {
	cases := map[string]string{
		"iso_a4_210x297mm":   "A4",
		"iso_a3_297x420mm":   "A3",
		"na_letter_8.5x11in": "letter",
		"na_legal_8.5x14in":  "legal",
		"iso_a5_148x210mm":   "A5",
		"iso_b5_176x250mm":   "B5",
		"jis_b4_257x364mm":   "B4",
		"bogus":              "A4",
	}
	for in, want := range cases {
		if got := PaperName(in); got != want {
			t.Errorf("PaperName(%q)=%q want %q", in, got, want)
		}
	}
}

func TestParseStatus(t *testing.T) {
	idle := ParseStatus([]byte(`{"PrinterStatus":0,"WorkOffline":false,"JobCount":0}`))
	if !idle.Idle || idle.Stopped {
		t.Fatalf("idle: %+v", idle)
	}
	off := ParseStatus([]byte(`{"PrinterStatus":0,"WorkOffline":true,"JobCount":0}`))
	assertStopped(t, off, "offline-report")
	for _, code := range []string{"7", "5"} {
		st := ParseStatus([]byte(`{"PrinterStatus":` + code + `,"WorkOffline":false,"JobCount":1}`))
		if !st.Stopped || st.Message != "Sharp printer is offline or out of paper" {
			t.Fatalf("status %s: %+v", code, st)
		}
	}
	if st := ParseStatus([]byte(`{"PrinterStatus":5}`)); len(st.Reasons) == 0 || st.Reasons[0] != "media-empty-error" {
		t.Fatalf("paper out reasons %+v", st.Reasons)
	}
	if st := ParseStatus([]byte(`garbage`)); !st.Idle {
		t.Fatalf("unparseable status should not block printing: %+v", st)
	}
}

func assertStopped(t *testing.T, st state.PrinterState, reason string) {
	t.Helper()
	if !st.Stopped || len(st.Reasons) == 0 || st.Reasons[0] != reason || st.Message != "Sharp printer is offline or out of paper" {
		t.Fatalf("got %+v", st)
	}
}
