package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/ui"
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
	Extra                 []uuid.UUID `json:",omitempty"`
	Anchor                uuid.UUID   `json:",omitzero"`
	Hierarchy             bool        `json:",omitempty"`
	Filter                string      `json:",omitempty"`
	Material              uuid.UUID   `json:",omitzero"`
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

// Only the update thread reads editor state. A background writer receives
// immutable bytes, with at most one atomic rename in flight.
type workspaceCheckpoint struct {
	next    time.Time
	latest  []byte
	pending <-chan error
}

func (e *editor) workspaceBytes() ([]byte, error) {
	w := workspace{
		Version: 1, Active: filepath.Clean(e.file), Dock: e.dock,
		Focus: e.focus, Angle: e.angle, Tilt: e.tilt, Distance: e.distance,
		Axis: e.axis, Tool: e.mode, Local: e.local,
		Hierarchy: len(e.hierarchy) > 0, Filter: e.filter,
	}
	if e.lab != nil {
		w.Dock = e.lab.dock // Mission temporarily overrides panel sizes.
	}
	if len(e.rows) > 0 {
		w.Selection = e.rows[e.selected].id
		w.Anchor = e.rows[e.anchor].id
		for id := range e.extra {
			w.Extra = append(w.Extra, id)
		}
		slices.SortFunc(w.Extra, uuid.UUID.Compare)
	}
	if e.mat != nil && !e.mat.pending {
		w.Material = e.mat.id.UUID()
	}
	for name := range e.opened {
		w.Open = append(w.Open, name)
	}
	if len(w.Open) == 0 {
		w.Open = []string{w.Active}
	}
	slices.Sort(w.Open)
	return json.Marshal(w)
}

func writeWorkspace(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return core.WriteFileAtomic(path, data)
}

// Checkpoint navigation during ordinary editing, independently of the
// document writers. No scene data or preview state goes into this file.
func (e *editor) checkpointWorkspace(now time.Time) error {
	c := &e.checkpoints
	if c.pending != nil {
		select {
		case err := <-c.pending:
			c.pending = nil
			if err != nil {
				c.latest = nil
				return err
			}
		default:
			return nil
		}
	}
	if !e.ready || e.play != nil || e.drag != nil || e.lab != nil && e.lab.preview || now.Before(c.next) {
		return nil
	}
	c.next = now.Add(250 * time.Millisecond)
	// A fresh, untouched launch should not displace a recovery session.
	if c.latest == nil && !e.doc.Dirty() && e.mat == nil {
		dirty := false
		for _, d := range e.opened {
			if d.Dirty() {
				dirty = true
				break
			}
		}
		if !dirty {
			return nil
		}
	}
	data, err := e.workspaceBytes()
	if err != nil || bytes.Equal(data, c.latest) {
		return err
	}
	path := e.workspacePath()
	if e.journals == nil {
		if err := writeWorkspace(path, data); err != nil {
			return err
		}
	} else {
		done := make(chan error, 1)
		if err := e.journals.Go("workspace", func(context.Context) error {
			defer close(done)
			done <- writeWorkspace(path, data)
			return nil
		}); err != nil {
			return err
		}
		c.pending = done
	}
	c.latest = data
	return nil
}

// Before saving, entering Play or shutting down, drain the older write
// and publish the current navigation only after all journals are durable.
func (e *editor) saveWorkspace() error {
	if e.doc == nil {
		return nil
	}
	if e.checkpoints.pending != nil {
		<-e.checkpoints.pending
		e.checkpoints.pending = nil
		e.checkpoints.latest = nil
	}
	if err := e.doc.RetryJournal(); err != nil {
		return err
	}
	if e.mat != nil && !e.mat.pending {
		if err := e.mat.doc.Session().RetryJournal(); err != nil {
			return err
		}
	}
	for _, d := range e.opened {
		if d != e.doc {
			if err := d.RetryJournal(); err != nil {
				return err
			}
		}
	}
	data, err := e.workspaceBytes()
	if err != nil {
		return err
	}
	if err := writeWorkspace(e.workspacePath(), data); err != nil {
		return err
	}
	e.checkpoints.latest = data
	return nil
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
	if utf8.RuneCountInString(w.Filter) > maxFilter || !w.Dock.Valid() || w.Version != 1 ||
		w.Axis < 0 || w.Axis > 2 || w.Tool > scale || w.Tilt < -.96 || w.Tilt > 2.12 ||
		w.Distance < 2 || w.Distance > 45 || !slices.Contains(w.Open, w.Active) {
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
	if w.Hierarchy {
		if err := e.toggleHierarchy(); err != nil {
			return err
		}
	}
	e.dock = w.Dock
	e.axis, e.mode, e.local = w.Axis, w.Tool, w.Local
	e.tilt = w.Tilt
	e.angle, e.distance, e.focus = w.Angle, w.Distance, w.Focus
	e.status = "Restored session    /    " + w.Active
	for _, name := range w.Open {
		d := e.doc
		if name != w.Active {
			d = e.opened[name]
		}
		if d.PendingMerge() {
			e.status += "    /    Review disk changes in " + name + " before saving"
			break
		}
	}
	// Rebind by entity ID. Ignore rows deleted since the checkpoint,
	// and never attach their selection to an unrelated replacement.
	e.setFilter(w.Filter)
	selected := make(map[uuid.UUID]bool, len(w.Extra))
	for _, id := range w.Extra {
		selected[id] = true
	}
	primary, anchor := -1, -1
	extra := make(map[uuid.UUID]bool, len(w.Extra))
	for i, r := range e.rows {
		if r.id == w.Selection {
			primary = i
		} else if selected[r.id] {
			extra[r.id] = true
		}
		if r.id == w.Anchor {
			anchor = i
		}
	}
	if primary >= 0 {
		e.selectRow(primary, false, false)
		e.extra = extra
		if anchor >= 0 {
			e.anchor = anchor
		}
	}
	e.refresh()
	if w.Material != (uuid.UUID{}) {
		return e.editMaterialWith(assets.GUID(w.Material), document.Recovery{Replay: true, Safe: e.recovery.Safe})
	}
	return nil
}
