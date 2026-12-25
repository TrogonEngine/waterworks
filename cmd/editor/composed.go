package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/waterworks/game/rooms"
)

func (e *editor) sceneDocuments() []*document.Document {
	docs := []*document.Document{e.doc}
	for _, d := range e.opened {
		if d != e.doc {
			docs = append(docs, d)
		}
	}
	slices.SortFunc(docs[1:], func(a, b *document.Document) int { return strings.Compare(a.World().Name(), b.World().Name()) })
	return docs
}

// saveAll brings every room's links up to date with where entities are
// now (decision 0025), then saves. The index is built before saving from
// the open documents' snapshots and the closed files on disk. Open
// documents relink before the save, so a room that was not part of a move
// is written with the new link; closed files are rewritten only once the
// save succeeded, so a failed save leaves every file as it was.
func (e *editor) saveAll() error {
	docs := e.sceneDocuments()
	idx, b, err := e.currentRooms()
	if err != nil {
		return err
	}
	if idx != nil {
		for _, d := range docs {
			if _, err := d.Relink(idx); err != nil {
				return err
			}
		}
	}
	if err := document.SaveAll(docs); err != nil {
		return err
	}
	if idx == nil {
		return nil
	}
	return e.relinkClosedScenes(idx, b)
}

// currentRooms indexes the level's rooms as they are now: open documents
// from their snapshots, closed rooms from disk. It returns nil for a scene
// opened on its own, outside a level.
func (e *editor) currentRooms() (*world.RefIndex, *rooms.Bundle, error) {
	if e.opened == nil || e.level == "" {
		return nil, nil, nil
	}
	b, err := e.levelSources()
	if err != nil {
		return nil, nil, err
	}
	idx, err := e.roomIndex(b)
	if err != nil {
		return nil, nil, err
	}
	return idx, b, nil
}

// relinkClosedScenes rewrites the links table of room files that are not
// open when a link there names a room that no longer holds the entity:
// after a move to another room was saved (decision 0025). It runs after
// the save, not on the move, because the move stays undoable and in
// memory until then; until it is saved the files on disk still agree. A file that only
// holds bare references keeps resolving through the index and is left
// alone. Open documents relink themselves (Document.Relink).
func (e *editor) relinkClosedScenes(idx *world.RefIndex, b *rooms.Bundle) error {
	st, _ := world.StoreOf(e.doc.World())
	types := st.Types()
	var errs []error
	for _, scene := range idx.StaleLinks() {
		i := slices.Index(b.SceneIDs, scene)
		if i < 1 {
			continue // the level is always open
		}
		path := filepath.Join(filepath.Dir(e.level), b.RoomFiles[i-1])
		if e.opened[path] != nil {
			continue
		}
		data := b.Scenes[i]
		sc, err := world.ParseScene(data, types, world.SceneMigrations())
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
			continue
		}
		want := idx.Links(scene)
		wrong := false
		for id, at := range sc.Links {
			if to, ok := want[id]; ok && to != at {
				wrong = true
			}
		}
		if !wrong {
			continue
		}
		out, err := world.RelinkScene(data, types, func(id uuid.UUID) (uuid.UUID, bool) {
			to, ok := want[id]
			return to, ok
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
			continue
		}
		full := filepath.Join(e.root, path)
		err = core.WriteFileAtomicChecked(full, out, func() error {
			disk, err := os.ReadFile(full)
			if err == nil && !bytes.Equal(disk, data) {
				return document.ErrExternal
			}
			return err
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
		}
	}
	return errors.Join(errs...)
}

func (e *editor) movePicker() error {
	if len(e.rows) == 0 {
		return fmt.Errorf("select an entity to move")
	}
	b, err := e.levelSources()
	if err != nil {
		return err
	}
	files := append([]string{filepath.Base(e.level)}, b.RoomFiles...)
	if !slices.Contains(files, filepath.Base(e.file)) {
		return fmt.Errorf("active scene is not linked")
	}
	e.menu = menuState{group: moveScene, files: slices.DeleteFunc(files, func(name string) bool { return name == filepath.Base(e.file) })}
	return nil
}

// The room snapshots include unsaved edits. Expand closed prefab sources
// only for indexing, without opening extra edit worlds or writing files.
func (e *editor) roomIndex(b *rooms.Bundle) (*world.RefIndex, error) {
	st, _ := world.StoreOf(e.doc.World())
	types := st.Types()
	idx := world.NewRefIndex()
	src := b.PrefabSource(types)
	for i, data := range b.Scenes {
		if err := idx.IndexFile(b.SceneIDs[i], data, types, world.SceneMigrations(), src); err != nil {
			return nil, err
		}
	}
	return idx, nil
}

func (e *editor) moveSelection(name string, failOnRefs bool) error {
	if len(e.rows) == 0 {
		return fmt.Errorf("select an entity to move")
	}
	if e.play != nil || e.drag != nil {
		return fmt.Errorf("finish Play or dragging before moving rooms")
	}
	b, err := e.levelSources()
	if err != nil {
		return err
	}
	if name != filepath.Base(e.level) && !slices.Contains(b.RoomFiles, name) {
		return fmt.Errorf("destination is not linked")
	}
	path := filepath.Join(filepath.Dir(e.level), name)
	dst, err := e.roomDocument(path, b)
	if err != nil {
		return err
	}
	idx, err := e.roomIndex(b)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for i, r := range e.rows {
		if e.marked(i) {
			if r.id == b.SceneIDs[0] {
				return fmt.Errorf("cannot move the level root")
			}
			ids = append(ids, r.id)
		}
	}
	revision := e.doc.Revision()
	err = e.doc.MoveTo(dst, ids, idx, failOnRefs)
	if e.doc.Revision() != revision {
		e.menu = menuState{}
		e.pendingPick = nil
		err = errors.Join(err, e.syncRows(nil))
		e.refresh()
		if err == nil {
			e.status = fmt.Sprintf("Moved selection to %s    /    Save all scenes", name)
		}
	}
	return err
}
