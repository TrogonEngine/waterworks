package input_test

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/input"
)

func start(t *testing.T) (*core.App, *core.ActionMap) {
	t.Helper()
	a := core.NewApp()
	if err := input.Install(a); err != nil {
		t.Fatal(err)
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	return a, a.MustResource[*core.ActionMap]()
}

func tick(t *testing.T, a *core.App, events ...core.InputEvent) core.ActionSnapshot {
	t.Helper()
	for _, e := range events {
		if !a.Input().Push(e) {
			t.Fatalf("rejected %+v", e)
		}
	}
	if err := (core.ManualDriver{}).Step(a); err != nil {
		t.Fatal(err)
	}
	return *a.MustResource[*core.ActionSnapshot]()
}

func key(code uint16) core.InputEvent { return core.InputEvent{Kind: core.InputPress, Code: code} }
func up(code uint16) core.InputEvent  { return core.InputEvent{Kind: core.InputRelease, Code: code} }

func axis(code uint16, v float32) core.InputEvent {
	return core.InputEvent{Kind: core.InputAxis, Device: core.DeviceGamepad, Code: code, X: v}
}

func TestActionContexts(t *testing.T) {
	a, m := start(t)
	esc := platform.KeyEscape
	if !m.SetContext("menu", true) {
		t.Fatal("no menu")
	}
	a.MustResource[*core.InputCapture]().Consume(core.DeviceKeyboard, esc)
	if s := tick(t, a, key(esc)); s.Down|s.Pressed != 0 {
		t.Fatal(s)
	}
	if s := tick(t, a, key(esc), up(esc)); s.Down|s.Pressed|s.Released != 0 {
		t.Fatal(s)
	}
	if s := tick(t, a, key(esc)); s.Pressed != m.Action("resume") || s.Down == 0 {
		t.Fatal(s)
	}
	m.SetContext("menu", false)
	if s := tick(t, a, key(esc)); s.Down != 0 || s.Released != m.Action("resume") {
		t.Fatal(s)
	}
	s := tick(t, a, up(esc), key(esc), up(esc))
	if s.Pressed != m.Action("pause") || s.Released != s.Pressed || s.Down != 0 {
		t.Fatal(s)
	}
	tick(t, a, key(platform.KeyW), key(platform.KeyE), axis(0, 1))
	in := a.Input().Snapshot()
	if n := testing.AllocsPerRun(1000, func() { m.Step(in, core.InputCapture{}) }); n != 0 {
		t.Fatalf("action allocations: %v", n)
	}
	s = tick(t, a, core.InputEvent{Kind: core.InputFocus})
	if s.Down != 0 || s.MoveX != 0 || s.MoveY != 0 || s.Released != m.Action("move.forward")|m.Action("interact") {
		t.Fatal(s)
	}
}

func TestMoveAxisCombine(t *testing.T) {
	a, _ := start(t)
	if s := tick(t, a, key(platform.KeyW), axis(1, -1)); s.MoveY != 1 {
		t.Fatal(s)
	}
	s := tick(t, a, axis(0, 1))
	if speed := 4.5 * math.Hypot(float64(s.MoveX), float64(s.MoveY)); speed > 4.500001 || speed < 4.499999 || s.MoveX*2 != s.MoveY {
		t.Fatal(s, speed)
	}
	a.MustResource[*core.InputCapture]().Gamepad = true
	if s = tick(t, a); s.MoveX != 0 || s.MoveY != 1 {
		t.Fatal(s)
	}
	if s = tick(t, a, up(platform.KeyW)); s.MoveX != 0 || s.MoveY != 0 {
		t.Fatal(s)
	}
	tick(t, a, axis(0, 0), axis(1, 0))
	if s = tick(t, a, axis(0, .25)); s.MoveX != .25 {
		t.Fatal(s)
	}
}

func TestButtonUnionAndMotion(t *testing.T) {
	a, m := start(t)
	mouse := core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse}
	motion := core.InputEvent{Kind: core.InputMotion, X: 3, Y: -2}
	s := tick(t, a, key(platform.KeyE), motion, mouse, motion)
	if s.Down != m.Action("interact") || s.LookX != 6 || s.LookY != -4 {
		t.Fatal(s)
	}
	if s = tick(t, a, up(platform.KeyE)); s.Released != 0 || s.Down == 0 || s.LookX != 0 {
		t.Fatal(s)
	}
	a.MustResource[*core.InputCapture]().Mouse = true
	if s = tick(t, a, motion); s.Down != 0 || s.Released != m.Action("interact") || s.LookX != 0 {
		t.Fatal(s)
	}
}

func TestActionRefocusAndSourceReset(t *testing.T) {
	a, m := start(t)
	pad := core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad}
	neutral := pad
	neutral.Kind = core.InputRelease
	tick(t, a, pad, axis(0, 1))
	tick(t, a, core.InputEvent{Kind: core.InputFocus})
	s := tick(t, a, core.InputEvent{Kind: core.InputFocus, X: 1}, pad, axis(0, .8))
	if s.Down != 0 || s.MoveX != 0 {
		t.Fatal(s)
	}
	tick(t, a, neutral, axis(0, 0))
	s = tick(t, a, pad, axis(0, .8))
	if s.Pressed != m.Action("interact") || s.MoveX != .8 {
		t.Fatal(s)
	}
	a.Input().SetAccepted(core.Sources(core.SourceAgent))
	agent := key(platform.KeyW)
	agent.Source = core.SourceAgent
	s = tick(t, a, key(platform.KeyA), agent)
	if s.Released != m.Action("interact") || s.MoveX != 0 || s.MoveY != 1 {
		t.Fatal(s)
	}
}

func TestModalStopsGameplayUntilRelease(t *testing.T) {
	a, m := start(t)
	tick(t, a, key(platform.KeyW), axis(0, 1))
	m.SetContext("menu", true)
	s := tick(t, a, key(platform.KeyE), core.InputEvent{Kind: core.InputMotion, X: 6}, key(platform.KeyEscape))
	if s.Released != m.Action("move.forward") || s.Down != m.Action("resume") || s.MoveX != 0 || s.MoveY != 0 || s.LookX != 0 {
		t.Fatal(s)
	}
	m.SetContext("menu", false)
	if s = tick(t, a, key(platform.KeyW), key(platform.KeyE)); s.Down != 0 || s.MoveX != 0 {
		t.Fatal(s)
	}
}
