// Package assets embeds the asset inventory, which the credits show.
package assets

import _ "embed"

// Licences is LICENCES.json: every asset the game ships, with its author
// and licence.
//
//go:embed LICENCES.json
var Licences []byte
