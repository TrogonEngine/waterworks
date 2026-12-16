//go:build js

package content

import (
	"errors"
	"io"
)

var (
	remote     io.ReaderAt = missing{}
	remoteSize int
)

// Use sets the pak the page serves. Call it once, before [Open].
func Use(r io.ReaderAt, size int) { remote, remoteSize = r, size }

func reader() io.ReaderAt { return remote }

// Size returns the pak's size in bytes.
func Size() int { return remoteSize }

type missing struct{}

func (missing) ReadAt([]byte, int64) (int, error) {
	return 0, errors.New("content: no pak; call Use first")
}
