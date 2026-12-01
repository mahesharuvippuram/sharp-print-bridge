//go:build !windows

package dnssd

import "sharpbridge/internal/config"

// Register is a no-op off Windows; Macs reach the bridge by IP regardless.
func Register(cfg config.Config, uuid string) (stop func(), err error) {
	return func() {}, nil
}
