package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"os"
	"testing"
)

func pullDebugLever(t *testing.T, e *editor, index int) {
	t.Helper()
	p := e.play
	if p.levers == nil {
		t.Fatal("missing debug lever")
	}
	f, err := os.Open("../../testdata/scenarios/refgame/maps.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	for i, step := range sc.Steps {
		if step.Assert == "book" {
			sc.Steps = sc.Steps[:i+1]
			break
		}
	}
	pilot := autopilot.Pilot{Session: p.sim, Step: func(f session.Frame) error {
		e.pending = append(e.pending, f)
		e.drivePlay()
		return p.failure
	}}
	if err := pilot.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	pos := p.levers.points[index]
	if err := pilot.Walk(pos[0], pos[2]+.7, false, 360); err != nil {
		t.Fatal(err)
	}
	e.pending = append(e.pending, session.Frame{Interact: true})
	e.drivePlay()
}

func launchWorkspace(t *testing.T, root string, restore bool) *editor {
	t.Helper()
	e := &editor{file: "waterworks.scene", root: root, debugLevers: true, distance: 13, angle: .43, width: 1440, height: 900}
	a := core.NewApp(e.diagnostics(), store.New(), components{})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(a.Start())
	t.Cleanup(func() { check(a.Shutdown()) })
	var err error
	e.doc, err = document.Open(a, root, e.file, restore)
	check(err)
	e.view, err = a.CreateWorld(core.WorldConfig{Name: "viewport", Mode: core.WorldEdit})
	check(err)
	check(e.buildPreview())
	if restore {
		check(e.restoreWorkspace())
	}
	return e
}

func TestRelaunchRestoresSession(t *testing.T) {
	const projectEnv = "GOD3_TEST_MAP_LEVER_PROJECT"
	if dir := os.Getenv(projectEnv); dir != "" {
		e := launchWorkspace(t, dir, false)
		for range 3 {
			if err := e.nextRoom(); err != nil {
				t.Fatal(err)
			}
		}
		if e.file != "gallery.scene" {
			t.Fatal(e.file)
		}
		for i, r := range e.rows {
			if r.name == "slate lamp" {
				e.selected = i
				break
			}
		}
		if e.rows[e.selected].name != "slate lamp" {
			t.Fatal("lamp missing")
		}
		e.dock = ui.Dock{Left: 2200, Right: 2300, Bottom: 1800, SelectionTab: true, SelectionFirst: true}
		e.angle, e.distance, e.axis, e.mode, e.local = 1.4, 17, 2, rotate, true
		e.shortcut(key(platform.KeyRight))
		if !e.doc.Dirty() {
			t.Fatal("edit failed")
		}
		if err := e.startPlay(); err != nil {
			t.Fatal(err)
		}
		pullDebugLever(t, e, 1)
		t.Fatal("watchdog did not terminate the hung process")
	}
	source := playEditor(t)
	root := source.root
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRelaunchRestoresSession$")
	cmd.Env = append(os.Environ(), projectEnv+"="+root)
	log, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 70 || !strings.Contains(string(log), "maps.runaway") {
		t.Fatalf("watchdog: %v %.500s", err, log)
	}
	reports, err := filepath.Glob(filepath.Join(root, ".engine", "reports", "hang-*.txt"))
	if err != nil || len(reports) != 1 {
		t.Fatal(reports, err)
	}
	report, err := os.ReadFile(reports[0])
	if err != nil || !strings.Contains(string(report), "maps.runaway") {
		t.Fatal("missing script in report", err)
	}
	start := time.Now()
	e := launchWorkspace(t, root, true)
	elapsed := time.Since(start)
	if e.dock != (ui.Dock{Left: 2200, Right: 2300, Bottom: 1800, SelectionTab: true, SelectionFirst: true}) {
		t.Fatal("layout lost", e.dock)
	}
	if elapsed >= 5*time.Second || len(e.opened) != 4 || e.file != "gallery.scene" || e.rows[e.selected].name != "slate lamp" || !e.doc.Dirty() || e.angle != 1.4 || e.distance != 17 || e.axis != 2 || !e.local || e.mode != rotate {
		t.Fatal(elapsed, e.file, len(e.opened), e.packet())
	}
	pos := e.position()
	if err := e.doc.Undo(); err != nil || e.doc.Dirty() || pos == e.position() {
		t.Fatal("recovered undo", err)
	}
	t.Logf("restored %d rooms with unsaved edits after maps.runaway in %s", len(e.opened), elapsed)
}
