package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefault(t *testing.T) {
	c := Default()
	if c.Port != 631 || c.AdvertisedName != "Sharp AR-6020D" || c.ShareName != "" || c.Location != "" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.MaxJobBytes != 200<<20 || c.JobTimeout != 5*time.Minute {
		t.Fatalf("unexpected limits: %+v", c)
	}
}

func TestLoadMissingFileReturnsDefault(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatal(err)
	}
	if c != Default() {
		t.Fatalf("got %+v", c)
	}
}

func TestLoadOverrides(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"windows_printer":"X","port":8631}`), 0o644)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.WindowsPrinter, want.Port = "X", 8631
	if c != want {
		t.Fatalf("got %+v want %+v", c, want)
	}
}

func TestDefaultJSONRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	b, err := DefaultJSON()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, b, 0o644)
	c, err := Load(p)
	if err != nil || c != Default() {
		t.Fatalf("got %+v err %v", c, err)
	}
}

func TestDisplayLocation(t *testing.T) {
	c := Default()
	c.Hostname = "PRINTPC"
	if got := c.DisplayLocation(); got != "Shared from PRINTPC" {
		t.Fatalf("got %q", got)
	}
	c.Location = "Office, 2nd floor"
	if got := c.DisplayLocation(); got != "Office, 2nd floor" {
		t.Fatalf("got %q", got)
	}
}
