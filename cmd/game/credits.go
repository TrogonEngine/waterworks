package main

import (
	"encoding/json"
	"path"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/trogonengine/waterworks/assets"
)

// creditLines lists the authors of the third-party assets, then the
// modules linked into this binary. The release archive carries the full
// licence texts.
func creditLines() ([]string, error) {
	var inventory struct {
		ThirdParty []struct{ Path, Author, Licence string } `json:"third_party"`
	}
	if err := json.Unmarshal(assets.Licences, &inventory); err != nil {
		return nil, err
	}
	lines := []string{"The Waterworks", "Trogon Engine", " "}
	for _, a := range inventory.ThirdParty {
		name := strings.TrimSuffix(path.Base(a.Path), path.Ext(a.Path))
		lines = append(lines, name+" · "+a.Author+" · "+a.Licence)
	}
	lines = append(lines, " ")
	if info, ok := debug.ReadBuildInfo(); ok {
		var modules []string
		for _, m := range info.Deps {
			modules = append(modules, m.Path)
		}
		slices.Sort(modules)
		lines = append(lines, modules...)
	}
	return lines, nil
}
