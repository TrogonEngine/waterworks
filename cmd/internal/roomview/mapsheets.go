//go:build !js

package roomview

import _ "embed"

//go:generate go run ../../../game/internal/mapbake

//go:embed maps.zip
var mapArchive []byte
