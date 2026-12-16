//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package main

import (
	"errors"
	"os"
)

var errRunning = errors.New("The Waterworks is already running")

// lockInstance is a no-op until the Windows lock lands with M7.9. A browser
// needs none.
func lockInstance(string) (*os.File, error) { return nil, nil }
