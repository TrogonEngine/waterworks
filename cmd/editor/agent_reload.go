//go:build agentapi

package main

// scene.reload and assets.reload in the live editor: an agent that edited
// files on disk has them read again at once. A scene also reloads by itself
// when its file changes (external.go); models do not.

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/document"
)

// reloadScene implements [agentapi.Config.ReloadScene]: it refuses while the
// human is in the middle of an edit, and refreshes the view.
func (e *editor) reloadScene(d *document.Document, digest [32]byte) error {
	if err := e.readyForExternal(); err != nil {
		return err
	}
	if err := d.InspectExternal(digest); err != nil {
		return err
	}
	if d == e.doc {
		e.refresh()
	}
	e.layer = nil
	e.status = "Agent reloaded " + d.World().Name() + "    /    Undo stops at the external change"
	return nil
}

// reloadAssets implements [agentapi.Config.ReloadAssets]. It imports the
// loaded models among paths again; what nothing has asked for is read when
// something does.
func (e *editor) reloadAssets(ctx context.Context, a *core.App, paths []string) ([]uuid.UUID, error) {
	changed, err := e.meshes.reload(ctx, paths)
	if err != nil || len(changed) == 0 {
		return nil, err
	}
	err = a.Do(ctx, func() error {
		if reg, ok := a.Resource[assets.Registry](); ok {
			if r, ok := reg.(interface{ Invalidate([]assets.GUID) }); ok {
				r.Invalidate(changed)
			}
		}
		for i := range e.rows {
			if r := &e.rows[i]; r.imported {
				if bounds, ok := e.meshes.resolve(r.shape); ok {
					r.frame(bounds)
				}
			}
		}
		e.refresh()
		e.layer, e.uploadDirty = nil, true
		return nil
	})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(changed))
	for i, g := range changed {
		ids[i] = g.UUID()
	}
	return ids, nil
}

// reload bakes the loaded models among paths again and returns the assets it
// replaced. It replaces none unless all of them bake.
func (m *meshLibrary) reload(ctx context.Context, paths []string) ([]assets.GUID, error) {
	root, err := assetRoot(m.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	items, err := browser.List(root)
	if err != nil {
		return nil, err
	}
	type result struct {
		id      uuid.UUID
		bounds  assets.AABB
		outputs [][]byte
	}
	var baked []result
	var changed []assets.GUID
	for _, item := range items {
		id := meshID(item)
		m.mu.Lock()
		_, loaded := m.bounds[id]
		m.mu.Unlock()
		if !loaded || !slices.Contains(paths, item.Path) {
			continue
		}
		// Without the lock: the editor's frame resolves meshes too.
		outputs, bounds, err := browser.Mesh(ctx, root, item)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", item.Path, err)
		}
		r := result{id: id, bounds: bounds}
		for _, out := range outputs {
			if drawn(item, out.GUID, out.Kind) {
				r.outputs = append(r.outputs, out.Data)
				changed = append(changed, out.GUID)
			}
		}
		baked = append(baked, r)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items = nil // list new files on the next resolve
	for _, r := range baked {
		for _, b := range r.outputs {
			if err := m.source.Put(b); err != nil {
				return nil, err
			}
		}
		m.bounds[r.id] = r.bounds
	}
	return changed, nil
}
