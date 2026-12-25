// Package content serves The Waterworks' baked assets from the .pak
// embedded in every binary, so a release build needs no file beside it
// (§13 M6.1, M6.2; §14: embed up to 300 MiB). The browser build embeds
// none and reads the pak from its host by range (§15.17).
//
// The pak is written by game/internal/pakbake from assets/; run
// go generate ./game/content after changing a source asset.
// TestEmbeddedPakIsCurrent fails while the embedded pak lags its sources.
package content

import (
	"github.com/trogonengine/trogon/assets/pak"
	contract "github.com/trogonengine/trogon/core/contracts/assets"
)

//go:generate go run ../internal/pakbake/gen

// MaxPakBytes is the confirmed ceiling for the embedded pak (§14: 300 MiB).
const MaxPakBytes = 300 << 20

// Open opens the pak and runs the startup check: header, index
// and footer checksums, 64-byte entry alignment and the limits table. It
// reads no entry; entries are read on demand.
func Open() (*pak.Reader, error) {
	lim := pak.DefaultLimits()
	lim.MaxEntryBytes = contract.DefaultLimits().MaxFileBytes
	return pak.Open(reader(), int64(Size()), lim)
}
