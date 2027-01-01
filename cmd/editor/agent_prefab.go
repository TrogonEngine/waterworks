//go:build agentapi

package main

import (
	"uuid"

	"github.com/trogonengine/trogon/core"
)

// prefabRoot answers agentapi.Config.PrefabRoot for the editor's worlds:
// the open document whose world w is knows its prefab instances
// (blueprint §15.9: capture boxes name a leaf's prefab root). It runs on
// the App goroutine, as the editor's own frame does.
func (e *editor) prefabRoot(w *core.World, id uuid.UUID) (uuid.UUID, bool) {
	for _, d := range e.opened {
		if d != nil && d.World() == w {
			return d.PrefabRoot(id)
		}
	}
	if e.doc != nil && e.doc.World() == w {
		return e.doc.PrefabRoot(id)
	}
	return uuid.UUID{}, false
}
