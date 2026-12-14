// Package content serves The Waterworks' baked assets from the .pak
// embedded in every binary, so a release build needs no file beside it
// (§13 M6.1, M6.2; §14: embed up to 300 MiB).
//
// The pak is written by game/internal/pakbake from assets/; run
// go generate ./game/content after changing a source asset.
// TestEmbeddedPakIsCurrent fails while the embedded pak lags its sources.
package content

import (
	_ "embed"
	"strings"

	"github.com/trogonengine/assets/pak"
	contract "github.com/trogonengine/core/contracts/assets"
)

//go:generate go run ../internal/pakbake/gen

// packed is a string so the embedded bytes stay read-only.
//
//go:embed waterworks.pak
var packed string

// MaxPakBytes is the confirmed ceiling for the embedded pak (§14: 300 MiB).
const MaxPakBytes = 300 << 20

// Open opens the embedded pak and runs the startup check: header, index
// and footer checksums, 64-byte entry alignment and the limits table. It
// reads no entry; entries are read on demand.
func Open() (*pak.Reader, error) {
	lim := pak.DefaultLimits()
	lim.MaxEntryBytes = contract.DefaultLimits().MaxFileBytes
	return pak.Open(strings.NewReader(packed), int64(len(packed)), lim)
}

// Size returns the embedded pak's size in bytes.
func Size() int { return len(packed) }
