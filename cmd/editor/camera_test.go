package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/rooms"
)

func TestViewportCamera(t *testing.T) {
	e, _ := newTestEditor(t)
	st, _ := world.StoreOf(e.view)
	cam := st.Get(e.camera, world.TransformComponentID).(*world.Transform)
	button := func(k core.InputKind, b uint16, x float32) {
		e.handle(core.InputEvent{Kind: k, Device: core.DeviceMouse, Code: b}, false, x, 400)
	}
	button(core.InputPress, platform.MouseMiddle, 10)
	if e.navigation != nil {
		t.Fatal("captured panel")
	}
	eye := cam.Position
	button(core.InputPress, platform.MouseMiddle, 720)
	e.navigation.dx = 90
	e.moveCamera()
	if cam.Position == eye || e.focus != (vec{}) {
		t.Fatal("orbit")
	}
	button(core.InputRelease, platform.MouseMiddle, 0)
	if e.navigation != nil {
		t.Fatal("release outside")
	}
	eye = cam.Position
	button(core.InputPress, platform.MouseRight, 720)
	e.navigation.dy = 200
	e.moveCamera()
	if cam.Position.Sub(eye).Len() > .00001 {
		t.Fatal("fly pivot moved", cam.Position, eye)
	}
	e.navigation.travel = vec{0, 0, -2}
	e.moveCamera()
	if cam.Position.Sub(eye).Len() < 1.999 {
		t.Fatal("fly")
	}
	e.shortcut(key(platform.KeyRight))
	if e.doc.Dirty() {
		t.Fatal("leaked command")
	}
	e.handle(core.InputEvent{Kind: core.InputFocus}, false, 0, 0)
	if e.navigation != nil {
		t.Fatal("capture after blur")
	}
}

func TestViewportPointerLock(t *testing.T) {
	if os.Getenv("GOD3_TEST_IDLE") != "1" {
		t.Skip("needs an isolated window server")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{root: t.TempDir(), file: "waterworks.scene", distance: 13, angle: .43}
	if err := os.WriteFile(filepath.Join(e.root, e.file), rooms.Level(), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	stage := 0
	send := func(ev core.InputEvent) {
		if !app.Input().Push(ev) {
			t.Error("input rejected")
		}
	}
	button := func(k core.InputKind, b uint16) {
		send(core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse, X: 720, Y: 400})
		send(core.InputEvent{Kind: k, Device: core.DeviceMouse, Code: b})
	}
	err = app.AddSystem(core.Update, core.System{Name: "test.camera", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		if e.win.Stats().Images < 1 || !e.win.Focused() {
			return
		}
		switch stage {
		case 0:
			button(core.InputPress, platform.MouseMiddle)
		case 1:
			if !e.win.PointerLocked() {
				return
			}
			send(core.InputEvent{Kind: core.InputMotion, X: 80})
		case 2:
			if e.angle == .43 {
				return
			}
			button(core.InputRelease, platform.MouseMiddle)
		case 3:
			if e.win.PointerLocked() {
				return
			}
			button(core.InputPress, platform.MouseRight)
		case 4:
			if !e.win.PointerLocked() {
				return
			}
			send(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyW})
		case 5:
			if e.focus.Len() < .05 {
				return
			}
			button(core.InputRelease, platform.MouseRight)
		case 6:
			if e.win.PointerLocked() {
				return
			}
			t.Logf("orbit yaw %.3f fly focus %v", e.angle, e.focus)
			app.RequestQuit()
		default:
			return
		}
		stage++
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err = e.win.Drive(ctx, app); err != nil || stage != 7 || e.err != nil {
		t.Fatal(stage, err, e.err)
	}
}
