package main

import (
	"math"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestCameraSmoothAt144Hz(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	prefs := settings.Defaults("en")
	sim, err := session.New(42, prefs)
	check(err)
	defer func() { check(sim.Close()) }()
	app := core.NewApp()
	check(input.Install(app))
	c := client{app: app, sim: sim, prefs: prefs, previous: sim.Position()}
	var lastScreen mgl32.Vec2
	var lastYaw, peak float64
	var frames, changes int
	var stepErr error
	check(app.AddSystem(core.FixedUpdate, core.System{Name: "camera.walk", After: []string{input.SystemName}, ReadsRes: core.Types(core.T[*core.ActionMap](), core.T[*core.ActionSnapshot]()), Run: func(ctx *core.SystemCtx) {
		c.previous = sim.Position()
		f := session.Actions(ctx.MustResource[*core.ActionMap](), *ctx.MustResource[*core.ActionSnapshot](), prefs, false)
		if stepErr == nil {
			stepErr = sim.Step(f)
		}
	}}))
	check(app.AddSystem(core.PostUpdate, core.System{Name: "camera.sample", Run: func(ctx *core.SystemCtx) {
		frames++
		if frames <= 330 {
			return
		} // clear the entry wall behind the camera
		alpha := ctx.Time().Alpha
		_, eye, rot := c.camera(alpha)
		// Independently project the interpolated feet into a 1080p view.
		target := c.previous.Mul(1 - alpha).Add(sim.Position().Mul(alpha))
		v := rot.Conjugate().Rotate(target.Sub(eye))
		focal := float32(540 / math.Tan(1.04/2))
		screen := mgl32.Vec2{v[0], v[1]}.Mul(-focal / v[2])
		dir := rot.Rotate(mgl32.Vec3{0, 0, -1})
		yaw := math.Atan2(float64(dir[0]), -float64(dir[2]))
		if frames > 331 {
			if yaw > lastYaw {
				changes++
			}
			peak = max(peak, float64(screen.Sub(lastScreen).Len()))
		}
		lastScreen, lastYaw = screen, yaw
	}}))
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	m := app.MustResource[*core.ActionMap]()
	c.menu.Tick(core.ActionSnapshot{Pressed: m.Action("activate")}, m, &c.prefs, false, -1)
	if !app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyW}) {
		t.Fatal("keypress rejected")
	}
	for i := range 475 {
		if i >= 330 && !app.Input().Push(core.InputEvent{Kind: core.InputMotion, Device: core.DeviceMouse, X: .75}) {
			t.Fatal("motion rejected")
		}
		check(app.Frame(time.Duration(i+1)*time.Second/144 - time.Duration(i)*time.Second/144))
		check(stepErr)
	}
	t.Logf("ticks %d, yaw changed %d/144, peak %.6f px", sim.Tick(), changes, peak)
	if sim.Position()[2] > -1 || changes != 144 || !(peak < .5) {
		t.Fatalf("feet %v, yaw changes %d, peak %f", sim.Position(), changes, peak)
	}
}
