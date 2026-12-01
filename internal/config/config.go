// Package config loads sharpbridge.json, falling back to defaults that work
// on the office print PC with no edits.
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"
)

type Config struct {
	Port           int    `json:"port"`
	AdvertisedName string `json:"advertised_name"`
	// Location is shown to Macs; empty means "Shared from <this PC's name>".
	Location string `json:"location"`
	// WindowsPrinter is the Windows printer queue to print to. Empty means:
	// the printer shared as ShareName, or else the only Sharp AR-6020D queue.
	WindowsPrinter string `json:"windows_printer"`
	ShareName      string `json:"share_name"`
	// Hostname is this PC's name, filled in at start (not stored).
	Hostname string `json:"-"`
	LogDir   string `json:"log_dir"`
	SpoolDir string `json:"spool_dir"`
	// SumatraPath empty means SumatraPDF.exe next to sharpbridge.exe.
	SumatraPath string        `json:"sumatra_path"`
	JobTimeout  time.Duration `json:"-"`
	MaxJobBytes int64         `json:"max_job_bytes"`
}

func Default() Config {
	return Config{
		Port:           631,
		AdvertisedName: "Sharp AR-6020D",
		LogDir:         `C:\ProgramData\SharpBridge\logs`,
		SpoolDir:       `C:\ProgramData\SharpBridge\spool`,
		JobTimeout:     5 * time.Minute,
		MaxJobBytes:    200 << 20,
	}
}

// Load reads path over the defaults. A missing file yields Default().
func Load(path string) (Config, error) {
	c := Default()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	var extra struct {
		JobTimeoutSeconds *int `json:"job_timeout_seconds"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return Default(), err
	}
	if err := json.Unmarshal(b, &extra); err != nil {
		return Default(), err
	}
	if extra.JobTimeoutSeconds != nil {
		c.JobTimeout = time.Duration(*extra.JobTimeoutSeconds) * time.Second
	}
	return c, nil
}

// DefaultJSON is the sharpbridge.json the installer writes when none exists.
func DefaultJSON() ([]byte, error) {
	c := Default()
	return json.MarshalIndent(struct {
		Config
		JobTimeoutSeconds int `json:"job_timeout_seconds"`
	}{c, int(c.JobTimeout / time.Second)}, "", "  ")
}

// DisplayLocation is the location text advertised to clients.
func (c Config) DisplayLocation() string {
	if c.Location != "" {
		return c.Location
	}
	if c.Hostname != "" {
		return "Shared from " + c.Hostname
	}
	return "Shared from Windows"
}
