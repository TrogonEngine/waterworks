//go:build !linux

package main

import (
	"errors"
	"io"
)

// inhibitShutdown has no equivalent outside Linux yet (M7.9): the atomic
// write still leaves the old or the new save.
func inhibitShutdown(string) (io.Closer, error) { return nil, errors.ErrUnsupported }
