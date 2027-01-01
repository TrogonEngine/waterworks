package main

import (
	"bytes"
	"github.com/trogonengine/waterworks/game/autopilot"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
)

func playEditor(t *testing.T) *editor {
	t.Helper()
	return playEditorPlugins(t)
}
func playEditorPlugins(t *testing.T, extra ...core.Plugin) *editor {
	t.Helper()
	e, root := testEditorPlugins(t, extra...)
	e.root = root
	for _, name := range roomFiles(t) {
		b, err := os.ReadFile(filepath.Join("../../game/rooms", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if err := e.stopPlay(); err != nil {
			t.Error(err)
		}
	})
	return e
}

// roomFiles lists the level's room scenes and prefabs with their .meta
// files, as they are in game/rooms. The level itself, waterworks.scene, is
// written by testEditorPlugins.
func roomFiles(t *testing.T) []string {
	t.Helper()
	var names []string
	for _, pattern := range []string{"*.scene", "*.scene.meta", "*.prefab", "*.prefab.meta"} {
		m, err := filepath.Glob(filepath.Join("../../game/rooms", pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range m {
			if name := filepath.Base(path); name != "waterworks.scene" {
				names = append(names, name)
			}
		}
	}
	return names
}

func TestEditThenPlayCollides(t *testing.T) {
	e := playEditor(t)
	for i, r := range e.rows {
		if r.name == "wall east" {
			e.selected = i
			break
		}
	}
	move := func(x float32) {
		pos := e.position()
		pos[0] = x
		if err := e.doc.Edit("wall", core.SetField(e.rows[e.selected].id, world.TransformComponentID, 1, core.Vec3Value(pos))); err != nil {
			t.Fatal(err)
		}
	}
	move(2.1)
	if err := e.startPlay(); err != nil {
		t.Fatal(err)
	}
	move(3.1)
	for range 80 {
		e.pending = append(e.pending, session.Frame{Right: 1, Run: true})
		e.drivePlay()
	}
	if x := e.play.sim.Position()[0]; x < 1.68 || x > 1.71 {
		t.Fatal("play used stale or live edits", x)
	}
	if err := e.stopPlay(); err != nil {
		t.Fatal(err)
	}
	if e.position()[0] != 3.1 || !e.doc.Dirty() {
		t.Fatal("edit changes lost")
	}
	if err := e.doc.Undo(); err != nil || e.position()[0] != 2.1 {
		t.Fatal(err, e.position())
	}
	b, err := os.ReadFile(filepath.Join(e.root, e.file))
	if err != nil || !bytes.Equal(b, rooms.Level()) {
		t.Fatal("play saved edits")
	}

	// Move the same wall across the tender's first leg in the pump hall.
	id := e.rows[e.selected].id
	if err := e.doc.Edit("patrol obstacle",
		core.SetField(id, world.TransformComponentID, 1, core.Vec3Value(vec{-6, -3, -34.4})),
		core.SetField(id, world.TransformComponentID, 3, core.Vec3Value(vec{.2, 3, 2}))); err != nil {
		t.Fatal(err)
	}
	if err := e.startPlay(); err != nil {
		t.Fatal(err)
	}
	s := e.play.sim
	detour := false
	for range 500 {
		e.pending = append(e.pending, session.Frame{})
		e.drivePlay()
		pos := s.TenderPosition()
		if pos[2] > -35.4 && pos[2] < -33.4 {
			if pos[0] > -6.4 && pos[0] < -5.6 {
				t.Fatalf("walked through wall at %v", pos)
			}
			detour = true
		}
		if s.Visits() > 0 {
			break
		}
	}
	if !detour || s.Visits() == 0 || s.Replans() != 0 {
		t.Fatalf("expected baked detour, position=%v visits=%d replans=%d", s.TenderPosition(), s.Visits(), s.Replans())
	}
}

func TestPIEPanicThenStop(t *testing.T) {
	e := playEditor(t)
	checkUnchanged := unchangedAfterStop(t, e)
	e.debugLevers = true
	if err := e.startPlay(); err != nil {
		t.Fatal(err)
	}
	p := e.play
	pullDebugLever(t, e, 0)
	if !p.paused || p.failure == nil || !strings.Contains(p.failure.Error(), "panicLever") || !strings.Contains(p.failure.Error(), "maps.panic") {
		t.Fatal("missing panic stack")
	}
	p.guard(func() error { t.Fatal("resumed after panic"); return nil })
	if err := e.stopPlay(); err != nil || e.play != nil || !e.doc.World().Alive() {
		t.Fatal(err)
	}
	checkUnchanged()
}

func TestPlayIsolation(t *testing.T) {
	e := playEditor(t)
	v, _ := world.StoreOf(e.view)
	count := v.Len()
	baseline := playGoroutineCount()
	for i := range 100 {
		if err := e.startPlay(); err != nil {
			t.Fatal(err)
		}
		e.pending = append(e.pending, session.Frame{Forward: 1})
		e.drivePlay()
		e.shortcut(key(platform.KeyF1 + 7))
		if !e.play.ejected {
			t.Fatal("eject")
		}
		e.shortcut(key(platform.KeyF1 + 7))
		if e.play.ejected {
			t.Fatal("return")
		}
		if err := e.stopPlay(); err != nil {
			t.Fatal(err)
		}
		if n := playGoroutineCount(); n > baseline+2 {
			t.Fatalf("cycle %d goroutines %d -> %d", i, baseline, n)
		}
		if e.doc.Dirty() || e.doc.Revision() != 0 || v.Len() != count {
			t.Fatalf("cycle %d leaked state", i)
		}
	}
	runtime.GC()
	if n := playGoroutineCount(); n > baseline+2 {
		t.Fatalf("goroutines %d -> %d", baseline, n)
	}
}

func unchangedAfterStop(t *testing.T, e *editor) func() {
	t.Helper()
	d := e.doc
	before, err := d.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	hash := d.World().StateHash()
	return func() {
		t.Helper()
		after, err := d.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if e.doc != d || d.World().StateHash() != hash || !bytes.Equal(before, after) || e.play != nil {
			t.Fatal("Play changed the edit world")
		}
	}
}

func TestPlayFromMapRoom(t *testing.T) {
	e := playEditor(t)
	for range 5 {
		if err := e.nextRoom(); err != nil {
			t.Fatal(err)
		}
	}
	if e.file != "maps.scene" || len(e.opened) != 6 {
		t.Fatal(e.file, len(e.opened))
	}
	check := unchangedAfterStop(t, e)
	f, err := os.Open("../../testdata/captures/lectern.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	e.shortcut(key(platform.KeyF1 + 4))
	if e.play == nil {
		t.Fatal(e.status)
	}
	elapsed := time.Since(start)
	t.Logf("Play from six open documents in %v", elapsed)
	p := e.play
	pilot := autopilot.Pilot{Session: p.sim, Step: func(f session.Frame) error {
		e.pending = append(e.pending, f)
		e.drivePlay()
		return p.failure
	}}
	if err := pilot.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	t.Logf("lectern at tick %d, feet %v", p.sim.Tick(), p.sim.Position())
	e.shortcut(chord{platform.KeyF1 + 4, false, true})
	check()
}
