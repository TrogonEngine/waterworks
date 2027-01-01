package main

import (
	"fmt"
	"os"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/waterworks/game/rooms"
)

// Resolve GUIDs from the level document first, then overlay every open
// room. PIE and navigation must see the same unsaved transforms.
func (e *editor) levelSources() (*rooms.Bundle, error) {
	return e.levelSourcesWith(nil, nil)
}

// An optional candidate replaces one document before prefab hashing and
// room assembly. Refuse to test an unchanged bundle for an unlinked scene.
func (e *editor) levelSourcesWith(candidate *document.Document, proposed []byte) (*rooms.Bundle, error) {
	if e.opened == nil {
		e.level = filepath.Clean(e.file)
		e.opened = map[string]*document.Document{e.level: e.doc}
	}
	used := false
	snapshot := func(d *document.Document) ([]byte, error) {
		if d == nil {
			return nil, fmt.Errorf("open a Waterworks level to run tests")
		}
		if d == candidate {
			used = true
			return proposed, nil
		}
		return d.Snapshot()
	}
	data, err := snapshot(e.opened[e.level])
	if err != nil {
		return nil, err
	}
	dir, err := os.OpenRoot(filepath.Dir(filepath.Join(e.root, e.level)))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	edits := map[string][]byte{}
	var prefab string
	for path, d := range e.opened {
		if filepath.Ext(path) == ".prefab" && (d == candidate || d.Dirty()) {
			if d == candidate {
				prefab = filepath.Base(path)
			}
			edits[filepath.Base(path)], err = snapshot(d)
			if err != nil {
				return nil, err
			}
		}
	}
	b, err := rooms.ResolveEdits(data, dir.FS(), edits)
	if err != nil {
		return nil, err
	}
	for i, file := range b.RoomFiles {
		if d := e.opened[filepath.Join(filepath.Dir(e.level), file)]; d != nil {
			b.Scenes[i+1], err = snapshot(d)
			if err != nil {
				return nil, err
			}
		}
	}
	if candidate != nil && !used {
		return nil, fmt.Errorf("selected document is not linked to this level")
	}
	if prefab != "" {
		if _, ok := b.PrefabFiles[prefab]; !ok {
			return nil, fmt.Errorf("prefab %q is missing from the level library", prefab)
		}
	}
	return b, nil
}

func (e *editor) nextRoom() error {
	if e.play != nil || e.drag != nil {
		return fmt.Errorf("finish the current operation before switching rooms")
	}
	if err := e.doc.RetryJournal(); err != nil {
		return err
	}
	b, err := e.levelSources()
	if err != nil {
		return err
	}
	next := e.level
	previous := e.level
	for _, file := range b.RoomFiles {
		path := filepath.Join(filepath.Dir(e.level), file)
		if previous == filepath.Clean(e.file) {
			next = path
			break
		}
		previous = path
	}
	return e.activateRoom(next, b)
}
func (e *editor) activateRoom(next string, b *rooms.Bundle) error {
	a := e.view.App()
	d, err := e.roomDocument(next, b)
	if err != nil {
		return err
	}
	// Build in a fresh world. A bad room cannot invalidate the active view.
	v, err := a.CreateWorld(core.WorldConfig{Name: "viewport:" + filepath.ToSlash(next), Mode: core.WorldEdit})
	if err != nil {
		return err
	}
	candidate := editor{view: v, doc: d, meshes: e.meshes}
	if err = candidate.buildPreview(); err != nil {
		_ = a.DestroyWorld(v)
		return err
	}
	if e.beforeBottle > 0 {
		e.distance, e.beforeBottle = e.beforeBottle, 0
	}
	e.switchHierarchy(next, candidate.rows)
	old := e.view
	e.file, e.doc, e.view, e.camera, e.rows, e.selected = next, d, v, candidate.camera, candidate.rows, 0
	e.focus = vec{}
	if next != e.level {
		st, _ := world.StoreOf(d.World())
		var largest float32
		for i, row := range e.rows {
			if !row.mesh {
				continue
			}
			ent, _ := st.Lookup(row.id)
			tr := st.Get(ent, world.GlobalTransformComponentID).(*world.GlobalTransform)
			if area := tr.Scale[0] * tr.Scale[2]; area > largest {
				largest, e.focus, e.selected = area, tr.Position, i
			}
		}
	}
	e.frameBottle()
	e.selectRow(e.selected, false, false)
	e.refresh()
	if e.setView != nil {
		e.setView(v.Name())
	}
	return a.DestroyWorld(old)
}

func (e *editor) roomDocument(next string, b *rooms.Bundle) (*document.Document, error) {
	return e.openRoomDocument(next, b, e.recovery.Replay)
}
func (e *editor) openRoomDocument(next string, b *rooms.Bundle, replay bool) (*document.Document, error) {
	a := e.view.App()
	d := e.opened[next]
	var err error
	if d == nil {
		d, err = document.OpenWithPrefabs(a, e.root, next, document.Recovery{Replay: replay, Safe: e.recovery.Safe}, b.PrefabSource(a.MustResource[*world.Types]()))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", next, err)
		}
		if err := d.StartJournalWriter(e.journals); err != nil {
			return nil, err
		}
		e.opened[next] = d
		e.showRecovery(next, d)
	}
	return d, nil
}

// A standalone prefab can itself contain nested instances. Resolve their
// GUIDs inside the document directory, just like opening one from a level.
func (e *editor) openInitial(a *core.App) (*document.Document, error) {
	if err := e.indexAssetKinds(a.MustResource[*world.Types]()); err != nil {
		return nil, err
	}
	if filepath.Ext(e.file) != ".prefab" {
		return document.OpenWithRecovery(a, e.root, e.file, e.recovery)
	}
	if !filepath.IsLocal(e.file) {
		return nil, fmt.Errorf("expected project-relative prefab path")
	}
	dir, err := os.OpenRoot(filepath.Dir(filepath.Join(e.root, e.file)))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	b, err := rooms.PrefabLibrary(dir.FS())
	if err != nil {
		return nil, err
	}
	return document.OpenWithPrefabs(a, e.root, e.file, e.recovery, b.PrefabSource(a.MustResource[*world.Types]()))
}

// Restore dirty prefab bases before documents that instantiate them.
// Follow dependencies even through intermediates that were not open.
func (e *editor) restoreOrder(open []string, b *rooms.Bundle) ([]string, error) {
	dir := filepath.Dir(e.level)
	roomsByPath := map[string]bool{}
	for _, name := range b.RoomFiles {
		roomsByPath[filepath.Join(dir, name)] = true
	}
	wanted := map[uuid.UUID]string{}
	var scenes []string
	for _, path := range open {
		if path == e.level {
			continue
		}
		name := filepath.Base(path)
		id, ok := b.PrefabFiles[name]
		if ok && path == filepath.Join(dir, name) && wanted[id] == "" {
			wanted[id] = path
		} else if roomsByPath[path] {
			delete(roomsByPath, path)
			scenes = append(scenes, path)
		} else {
			return nil, fmt.Errorf("session document %q is missing or not linked", path)
		}
		info, err := os.Lstat(filepath.Join(e.root, path))
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular document %q", path)
		}
	}
	src := b.PrefabSource(e.view.App().MustResource[*world.Types]())
	visited := map[uuid.UUID]bool{}
	var order []string
	var visit func(uuid.UUID) error
	visit = func(id uuid.UUID) error {
		if done, seen := visited[id]; seen {
			if !done {
				return fmt.Errorf("cyclic prefab %s", id)
			}
			return nil
		}
		visited[id] = false
		prefab, ok := src(id)
		if !ok {
			return fmt.Errorf("cannot resolve prefab %s", id)
		}
		for _, in := range prefab.Instances {
			if err := visit(in.Prefab); err != nil {
				return err
			}
		}
		visited[id] = true
		if name := wanted[id]; name != "" {
			order = append(order, name)
		}
		return nil
	}
	for _, path := range open {
		if id, ok := b.PrefabFiles[filepath.Base(path)]; ok {
			if err := visit(id); err != nil {
				return nil, err
			}
		}
	}
	return append(order, scenes...), nil
}
