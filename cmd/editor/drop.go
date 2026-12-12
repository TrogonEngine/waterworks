package main

import (
	"context"
	"fmt"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/contracts/ui"
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/browser"
	loader "github.com/trogonengine/trogon/plugins/assets"
)

// Resolve the same subasset on reopen as on drop. Only import sources
// referenced by the scene. A missing file keeps the greybox proxy.
type meshLibrary struct {
	root   string
	source *loader.MemSource
	items  map[uuid.UUID]browser.Item
	bounds map[uuid.UUID]assets.AABB
}

func (m *meshLibrary) resolve(id uuid.UUID) (assets.AABB, bool) {
	if m == nil {
		return assets.AABB{}, false
	}
	if bounds, ok := m.bounds[id]; ok {
		return bounds, true
	}
	if m.items == nil {
		m.items = map[uuid.UUID]browser.Item{}
		root, err := assetRoot(m.root)
		if err != nil {
			return assets.AABB{}, false
		}
		defer root.Close()
		items, err := browser.List(root)
		if err != nil {
			return assets.AABB{}, false
		}
		for _, item := range items {
			if item.Importer == "gltf" {
				m.items[meshID(item)] = item
			}
		}
	}
	item, ok := m.items[id]
	if !ok {
		return assets.AABB{}, false
	}
	delete(m.items, id)
	bounds, err := m.load(item)
	return bounds, err == nil
}

func meshID(item browser.Item) uuid.UUID {
	return assets.DeriveGUID(item.ID, assets.KindMesh, "mesh/0").UUID()
}

func (m *meshLibrary) load(item browser.Item) (assets.AABB, error) {
	root, err := assetRoot(m.root)
	if err != nil {
		return assets.AABB{}, err
	}
	defer root.Close()
	outputs, bounds, err := browser.Mesh(context.Background(), root, item)
	if err != nil {
		return bounds, err
	}
	// Provide embedded materials and textures to the scene renderer too.
	for _, out := range outputs {
		if out.GUID.UUID() != meshID(item) && out.Kind != assets.KindMaterial && out.Kind != assets.KindTexture {
			continue
		}
		if err = m.source.Put(out.Data); err != nil {
			return bounds, err
		}
	}
	if m.bounds == nil {
		m.bounds = map[uuid.UUID]assets.AABB{}
	}
	m.bounds[meshID(item)] = bounds
	return bounds, nil
}

func (e *editor) finishDrop(x, y float32) {
	item := *e.browser.drag
	e.browser.drag = nil
	e.layer = nil
	l, r, b := e.dock.Sizes(e.width, e.height)
	if x <= float32(l) || x >= float32(e.width-r) || y <= ui.EditorTop || y >= float32(e.height-b) || e.play != nil && (!e.play.ejected || e.play.failure != nil) {
		return
	}
	if err := e.dropMesh(item, x, y); err != nil {
		e.browser.page.status = err.Error()
		e.status = err.Error()
		return
	}
	e.browser.page.status = "Placed " + item.Path + "    /    Ctrl+Z to undo"
	if e.play != nil {
		e.browser.page.status = "Play only    /    Ctrl+K to keep " + item.Path
	}
	e.status = e.browser.page.status
}

func (e *editor) dropMesh(item browser.Item, x, y float32) error {
	origin, dir := e.viewportRay(x, y)
	if p := e.play; p != nil {
		if !p.ejected || p.failure != nil {
			return fmt.Errorf("eject before placing a play mesh")
		}
		origin = e.cameraRotation().Rotate(vec{0, 0, e.distance}).Add(p.focus).Add(vec{0, .85, 0})
	}
	if dir[1] >= -1e-5 || origin[1] <= 0 {
		return fmt.Errorf("point at the ground to place a mesh")
	}
	hit := origin.Add(dir.Mul(-origin[1] / dir[1]))
	bounds, err := e.meshes.load(item)
	if err != nil {
		return err
	}
	hit[1] = -bounds.Min[1]
	name, err := core.NewText(filepath.Base(item.Path))
	if err != nil {
		return err
	}
	components := []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(name)}}},
		{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(hit)}}},
		{Name: "gfx.mesh_instance", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(meshID(item))}}},
	}
	if p := e.play; p != nil {
		st, _ := world.StoreOf(p.view)
		id := uuid.NewV4()
		if _, exists := st.Lookup(id); exists {
			return fmt.Errorf("play entity id collision")
		}
		scene := &world.Scene{Entities: []world.SceneEntity{{ID: id, Components: components}}}
		if _, err := world.Instantiate(st, scene, core.BakedPersist); err != nil {
			if obj, ok := st.Lookup(id); ok {
				_ = st.Destroy(obj)
			}
			return err
		}
		e.selectPlay(id, false)
		return nil
	}
	id, err := e.doc.Spawn("Place mesh", components)
	if id != (uuid.UUID{}) {
		if syncErr := e.syncRows(map[uuid.UUID]uuid.UUID{id: id}); syncErr != nil {
			return syncErr
		}
		e.refresh()
	}
	return err
}
