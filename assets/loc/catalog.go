// Package loc embeds the reference game's source catalogues for builds
// without a baked asset pack.
package loc

import "embed"

// Files contains one JSON catalogue per locale.
//
//go:embed *.json
var Files embed.FS
