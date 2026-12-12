package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/contracts/ui"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/document"
)

// Workspace files contain navigation state only. Scene edits live in
// document journals and are always replayed against their original base.
type workspace struct {
	Dock                  ui.Dock
	Version               int
	Open                  []string
	Active                string
	Selection             uuid.UUID
	Material              uuid.UUID `json:",omitzero"`
	Focus                 vec
	Angle, Distance, Tilt float32
	Axis                  int
	Tool                  tool
	Local                 bool
}

func (e *editor) workspacePath() string {
	level := e.level
	if level == "" {
		level = filepath.Clean(e.file)
	}
	return filepath.Join(e.root, ".engine", "sessions", fmt.Sprintf("%x.json", sha256.Sum256([]byte(level))))
}

func (e *editor) saveWorkspace() error {
	if e.doc == nil {
		return nil
	}
	if err := e.doc.RetryJournal(); err != nil {
		return err
	}
	w := workspace{Dock: e.dock, Version: 1, Active: filepath.Clean(e.file), Focus: e.focus, Angle: e.angle, Tilt: e.tilt, Distance: e.distance, Axis: e.axis, Tool: e.mode, Local: e.local}
	if len(e.rows) > 0 {
		w.Selection = e.rows[e.selected].id
	}
	if e.mat != nil && !e.mat.pending {
		if err := e.mat.doc.Session().RetryJournal(); err != nil {
			return err
		}
		w.Material = e.mat.id.UUID()
	}
	for name, d := range e.opened {
		if d != e.doc {
			if err := d.RetryJournal(); err != nil {
				return err
			}
		}
		w.Open = append(w.Open, name)
	}
	if len(w.Open) == 0 {
		w.Open = []string{w.Active}
	}
	slices.Sort(w.Open)
	path := e.workspacePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(path, data)
}

func (e *editor) restoreWorkspace() error {
	data, err := os.ReadFile(e.workspacePath())
	if err != nil {
		return err
	}
	var w workspace
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	if !w.Dock.Valid() || w.Version != 1 || w.Axis < 0 || w.Axis > 2 || w.Tool > scale || w.Tilt < -.96 || w.Tilt > 2.12 || w.Distance < 2 || w.Distance > 45 || !slices.Contains(w.Open, w.Active) {
		return fmt.Errorf("invalid editor session")
	}
	level := filepath.Clean(e.file)
	if !slices.Contains(w.Open, level) {
		return fmt.Errorf("editor session belongs to another level")
	}
	if len(w.Open) > 1 {
		b, err := e.levelSources()
		if err != nil {
			return err
		}
		order, err := e.restoreOrder(w.Open, b)
		if err != nil {
			return err
		}
		for _, name := range order {
			d, err := e.openRoomDocument(name, b, true)
			if err != nil {
				return fmt.Errorf("restore %s: %w", name, err)
			}
			if filepath.Ext(name) == ".prefab" && d.Dirty() {
				b, err = e.levelSources()
				if err != nil {
					return err
				}
			}
		}
		if w.Active != level {
			if err := e.activateRoom(w.Active, b); err != nil {
				return err
			}
		}
	}
	e.dock = w.Dock
	e.axis, e.mode, e.local = w.Axis, w.Tool, w.Local
	e.tilt = w.Tilt
	e.angle, e.distance, e.focus = w.Angle, w.Distance, w.Focus
	e.status = "Restored session    /    " + w.Active
	for i, r := range e.rows {
		if r.id == w.Selection {
			e.selectRow(i, false, false)
			break
		}
	}
	e.refresh()
	if w.Material != (uuid.UUID{}) {
		return e.editMaterialWith(assets.GUID(w.Material), document.Recovery{Replay: true, Safe: e.recovery.Safe})
	}
	return nil
}
