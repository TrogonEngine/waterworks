package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/contracts/world"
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

func (e *editor) saveAll() error { return document.SaveAll(e.sceneDocuments()) }

func (e *editor) movePicker() error {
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
