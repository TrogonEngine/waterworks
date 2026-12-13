//go:build nullbackend

package main

import (
	"os"
	"testing"
)

// A null build can encode a frame, but its blank readback must never
// become a reference image or count as a successful comparison.
const pngBackend = "null"

func requirePixels(t *testing.T) {
	t.Helper()
	if *update || os.Getenv("GOD3_GOLDEN_REQUIRE") == "1" {
		t.Fatal("nullbackend cannot generate or verify reference pixels")
	}
	t.Skip("pixel readback needs a graphics-enabled build")
}
