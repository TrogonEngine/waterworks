// Command scenefmt is Trogon's scene formatter with The Waterworks'
// component types, so game components in scenes and prefabs are decoded
// and checked like the engine's instead of kept as opaque JSON.
//
//	scenefmt [-check | -w] [-ext .scene,.prefab] path ...
package main

import (
	"os"

	"github.com/trogonengine/trogon/tools/scenefmt"
	"github.com/trogonengine/waterworks/game/components"
)

func main() {
	os.Exit(scenefmt.Main(os.Args[1:], os.Stdout, os.Stderr, components.Types()...))
}
