//go:build !windows

package main

import (
	"errors"

	"sharpbridge/internal/config"
	"sharpbridge/internal/jobs"
)

func newPrinter(config.Config) (jobs.Printer, error) {
	return nil, errors.New("printing to the Sharp only works on Windows; use --dev-out DIR to test")
}

func platformMain([]string) error {
	return errors.New("usage: sharpbridge run --dev-out DIR [--port N]")
}
