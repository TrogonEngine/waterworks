package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/waterworks/game/rooms"
)

func (e *editor) setRooms(root uuid.UUID, ids []uuid.UUID, label string) error {
	d := e.opened[e.level]
	const component = "waterworks.level"
	raw, err := d.Opaque(root, component)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	fields["rooms"], err = json.Marshal(ids)
	if err != nil {
		return err
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	e.hierarchy = nil
	return d.SetOpaque(label, root, component, data)
}

func (e *editor) reorderRoom(delta int) error {
	b, err := e.levelSources()
	if err != nil {
		return err
	}
	pos := slices.Index(b.RoomFiles, filepath.Base(e.file))
	other := pos + delta
	if pos < 0 || other < 0 || other >= len(b.RoomFiles) {
		return fmt.Errorf("no adjacent room in that direction")
	}
	ids := slices.Clone(b.SceneIDs[1:])
	ids[pos], ids[other] = ids[other], ids[pos]
	return e.setRooms(b.SceneIDs[0], ids, "Reorder rooms")
}

func (e *editor) unloadRoom() error {
	if e.file == e.level || e.level == "" {
		return fmt.Errorf("cannot unload the level")
	}
	if e.doc.Dirty() {
		return fmt.Errorf("save or undo changes before unloading")
	}
	b, err := e.levelSources()
	if err != nil {
		return err
	}
	file, d := e.file, e.doc
	if err := e.activateRoom(e.level, b); err != nil {
		return err
	}
	e.hierarchy = nil
	if err := d.Close(); err != nil {
		return err
	}
	delete(e.opened, file)
	e.status = "Unloaded " + filepath.Base(file) + "    /    Room history inactive"
	return nil
}

// Publish a fully written file exclusively. A pre-existing .meta,
// a racing creator or a symlink must never be overwritten.
func publishRoomFile(path string, data []byte) (func() error, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-room-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	info, statErr := f.Stat()
	if err = errors.Join(err, statErr, f.Close()); err != nil {
		return nil, err
	}
	if err = os.Link(f.Name(), path); err != nil {
		return nil, err
	}
	return func() error {
		current, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !os.SameFile(info, current) {
			return fmt.Errorf("new room file changed during creation")
		}
		return os.Remove(path)
	}, nil
}

// New room files are independent assets. Undo removes the link from the
// manifest but never deletes a file the user may already have edited.
func (e *editor) createRoom(name string) error {
	if name == "" || len(name) > 24 || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" || !filepath.IsLocal(name+".scene") {
		return fmt.Errorf("use 1 to 24 lowercase letters, digits or hyphens")
	}
	b, err := e.levelSources()
	if err != nil {
		return err
	}
	dir := filepath.Dir(filepath.Join(e.root, e.level))
	file := name + ".scene"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), file) || strings.EqualFold(entry.Name(), file+".meta") {
			return fmt.Errorf("scene or sidecar already exists")
		}
	}
	guid := uuid.NewV4()
	st, _ := world.StoreOf(e.doc.World())
	raw := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.name":{"text":%q},"world.transform":{"position":[0,0,0]}}}]}`, uuid.NewV4(), name)
	sc, err := world.ParseScene([]byte(raw), st.Types(), world.SceneMigrations())
	if err != nil {
		return err
	}
	scene, err := world.MarshalScene(sc, st.Types())
	if err != nil {
		return err
	}
	meta := fmt.Sprintf("{\n  \"schema_version\": 1,\n  \"guid\": \"%s\",\n  \"importer\": \"scene\"\n}\n", guid)
	path := filepath.Join(dir, file)
	undoScene, err := publishRoomFile(path, scene)
	if err != nil {
		return err
	}
	undoMeta, err := publishRoomFile(path+".meta", []byte(meta))
	if err != nil {
		return errors.Join(err, undoScene())
	}
	d := e.opened[e.level]
	before := d.Revision()
	err = e.setRooms(b.SceneIDs[0], append(slices.Clone(b.SceneIDs[1:]), guid), "Link new room")
	if err != nil && before == d.Revision() {
		return errors.Join(err, undoMeta(), undoScene())
	}
	if err != nil {
		return err
	}
	e.menu = menuState{}
	b, err = e.levelSources()
	if err != nil {
		return err
	}
	if err = e.activateRoom(filepath.Join(filepath.Dir(e.level), file), b); err != nil {
		return err
	}
	e.status = "Created " + file + "    /    Save all scenes to persist the link"
	return nil
}

// Only a room losing its link can be closed here. An unrelated open
// document or a dirty room must not disappear when undo changes the list.
func (e *editor) navigateScenes(redo bool) error {
	var removed []string
	var manifest bool
	err := document.UndoOwnChecked(e.sceneDocuments(), redo, func(d *document.Document, component string, payload []byte) error {
		if d != e.opened[e.level] || component != "waterworks.level" {
			return nil
		}
		before, err := e.levelSources()
		if err != nil {
			return err
		}
		dir := filepath.Dir(e.level)
		root, err := os.OpenRoot(filepath.Join(e.root, dir))
		if err != nil {
			return err
		}
		defer root.Close()
		candidate := fmt.Appendf(nil, `{"entities":[{"id":"%s","components":{"waterworks.level":%s}}]}`, before.SceneIDs[0], payload)
		after, err := rooms.Resolve(candidate, root.FS())
		if err != nil {
			return err
		}
		for _, name := range before.RoomFiles {
			file := filepath.Join(dir, name)
			if slices.Contains(after.RoomFiles, name) || e.opened[file] == nil {
				continue
			}
			if e.opened[file].Dirty() {
				return fmt.Errorf("save %s before removing its link", file)
			}
			removed = append(removed, file)
		}
		manifest = true
		return nil
	})
	if !manifest {
		return err
	}
	e.hierarchy = nil
	b, syncErr := e.levelSources()
	if syncErr != nil {
		return errors.Join(err, syncErr)
	}
	for _, file := range removed {
		if file == e.file {
			if syncErr = e.activateRoom(e.level, b); syncErr != nil {
				return errors.Join(err, syncErr)
			}
		}
		if syncErr = e.opened[file].Close(); syncErr != nil {
			return errors.Join(err, syncErr)
		}
		delete(e.opened, file)
	}
	return err
}
