//go:build !js

package content

import (
	_ "embed"
	"io"
	"strings"
)

// packed is a string so the embedded bytes stay read-only.
//
//go:embed waterworks.pak
var packed string

func reader() io.ReaderAt { return strings.NewReader(packed) }

// Size returns the pak's size in bytes.
func Size() int { return len(packed) }
