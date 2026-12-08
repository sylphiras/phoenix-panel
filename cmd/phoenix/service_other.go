//go:build !windows

package main

import (
	"context"
	"errors"
)

// On Linux Phoenix runs under systemd (see install.sh); the Windows service
// commands live in service_windows.go.

func isWindowsService() bool { return false }

func runAsService(func(ctx context.Context) error) error {
	return errors.New("not a Windows service")
}
