package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/platform"
)

const (
	newRoom   = "New room"
	moveScene = "Move to room"
	openScene = "Open scene or prefab"
	saveCopy  = "Save a copy"
)

func (m menuState) picking() bool {
	return m.group == newRoom || m.group == moveScene || m.group == openScene || m.group == saveCopy
}

func (e *editor) pickScene(save bool) error {
	if err := e.doc.RetryJournal(); err != nil {
		return err
	}
	group := openScene
	if save {
		group = saveCopy
	}
	dir := filepath.Dir(e.file)
	entries, err := os.ReadDir(filepath.Join(e.root, dir))
	if err != nil {
		return err
	}
	m := menuState{group: group}
	for _, entry := range entries {
		if ext := filepath.Ext(entry.Name()); entry.Type().IsRegular() && (ext == ".scene" || !save && ext == ".prefab") {
			m.files = append(m.files, entry.Name())
		}
	}
	e.menu = m
	return nil
}

func (m menuState) sceneOptions() []command {
	var out []command
	if m.group == saveCopy || m.group == newRoom {
		out = append(out, command{id: "scene.copy", label: "Create " + m.query + ".scene"})
	}
	for _, name := range m.files {
		if m.group != saveCopy && !strings.Contains(strings.ToLower(name), m.query) {
			continue
		}
		out = append(out, command{id: "scene.choose", label: name})
	}
	return out
}

func (m *menuState) typeName(k chord) {
	if k.ctrl || len(m.query) >= 24 {
		return
	}
	switch {
	case k.key >= platform.KeyA && k.key <= platform.KeyZ:
		m.query += string(rune('a' + k.key - platform.KeyA))
	case k.key >= platform.Key1 && k.key <= platform.Key9:
		m.query += string(rune('1' + k.key - platform.Key1))
	case k.key == platform.Key0:
		m.query += "0"
	case k.key == platform.KeyMinus:
		if k.shift {
			m.query += "_"
		} else {
			m.query += "-"
		}
	default:
		return
	}
	m.selected = 0
}

func (e *editor) chooseScene(c command) error {
	if e.menu.group == newRoom {
		return e.createRoom(e.menu.query)
	}
	if e.menu.group == moveScene {
		return e.moveSelection(c.label, false)
	}
	dir := filepath.Dir(e.file)
	if e.menu.group == saveCopy {
		if c.id == "scene.choose" {
			e.menu.query = strings.TrimSuffix(c.label, ".scene")
			e.menu.selected = 0
			return nil
		}
		name := e.menu.query + ".scene"
		if e.menu.query == "" || filepath.Base(name) != name || !filepath.IsLocal(name) {
			return fmt.Errorf("enter a scene name")
		}
		if err := e.saveSceneCopy(filepath.Join(e.root, dir, name)); err != nil {
			return err
		}
		e.status = "Saved copy    /    " + name
	} else {
		path := filepath.Join(dir, c.label)
		info, err := os.Lstat(filepath.Join(e.root, path))
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected a regular scene file")
		}
		b, err := e.levelSources()
		if err != nil {
			return err
		}
		if path != filepath.Clean(e.file) {
			if err = e.activateRoom(path, b); err != nil {
				return err
			}
		}
		e.status = "Opened    /    " + path
	}
	e.menu = menuState{}
	return nil
}

// Publish a complete snapshot without replacing an existing scene or
// moving the active document's journal and undo history to another path.
func (e *editor) saveSceneCopy(path string) error {
	data, err := e.doc.Snapshot()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".scene-copy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}
