//go:build !js && !windows && !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package main

import (
	"errors"
	"os"
)

var errRunning = errors.New("The Waterworks is already running")

// lockInstance is a no-op on platforms without a file lock.
func lockInstance(string) (*os.File, error) { return nil, nil }
