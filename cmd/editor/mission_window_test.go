package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
)

// Exercise ID-buffer selection and dragging in the startup dock using real
// input snapshots, including the conversion from framebuffer coordinates.
func TestMissionViewportWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_VIEWPORT") != "1" {
		t.Skip("requires an isolated display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{missionNow: true, file: "waterworks.scene", root: t.TempDir(), angle: .43, distance: 13, mode: translate}
	copyWindowProject(t, e.root)
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	var failure error
	fail := func(msg string) {
		failure = fmt.Errorf("%s: %s", msg, e.status)
		app.RequestQuit()
	}
	mouse := func(kind core.InputKind, x, y float32) {
		w, h := e.win.FramebufferSize()
		ev := core.InputEvent{Device: core.DeviceMouse, Kind: kind, X: x * float32(w) / float32(e.width), Y: y * float32(h) / float32(e.height)}
		if !app.Input().Push(ev) {
			fail("input queue full")
		}
	}
	stage := 0
	var initial vec
	err = app.AddSystem(core.Update, core.System{Name: "test.mission.viewport", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		if e.win.Stats().Images == 0 || failure != nil {
			return
		}
		if e.lab == nil || !e.lab.mission {
			fail("workspace closed")
			return
		}
		switch stage {
		case 0:
			stage++
			failure = app.Post(func() {
				for i, r := range e.rows {
					if r.name != "crate" {
						continue
					}
					e.selectRow(i, false, false)
					e.shortcut(key(platform.KeyF))
					e.selectRow((i+1)%len(e.rows), false, false)
					x, y, _ := e.projection()
					mouse(core.InputPointer, x, y)
					mouse(core.InputPress, x, y)
					mouse(core.InputRelease, x, y)
					return
				}
				fail("crate missing")
			})
		case 1:
			if e.pendingPick != nil || e.rows[e.selected].name != "crate" {
				return
			}
			initial = e.position()
			h := e.axes()[0]
			if !h.Visible {
				fail("handle not visible")
				return
			}
			mouse(core.InputPointer, h.To[0], h.To[1])
			mouse(core.InputPress, h.To[0], h.To[1])
			stage++
		case 2:
			if e.drag == nil {
				return
			}
			at := e.drag.origin.Add(e.drag.unit.Mul(76))
			mouse(core.InputPointer, at[0], at[1])
			mouse(core.InputRelease, at[0], at[1])
			stage++
		case 3:
			if e.drag != nil {
				return
			}
			if e.doc.Revision() != 1 || e.position() == initial {
				fail("drag not committed exactly once")
				return
			}
			stage++
			app.RequestQuit()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err = e.win.Drive(ctx, app); err != nil || failure != nil || e.err != nil || stage != 4 {
		t.Fatal(stage, err, failure, e.err, e.status)
	}
}
