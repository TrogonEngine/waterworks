package input_test

import (
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/input"
)

type keyLabels struct {
	platform.Window
	keys map[platform.Key]string
}

func (w keyLabels) KeyLabel(k platform.Key) string { return w.keys[k] }

func TestHUDPromptLabels(t *testing.T) {
	_, m := start(t)
	m.SetContext("menu", true)
	var p input.Prompts
	w := keyLabels{keys: map[platform.Key]string{}}
	for _, tc := range []struct {
		dev  core.InputDevice
		want string
	}{
		{core.DeviceKeyboard, "E"}, {core.DeviceMouse, "M1"}, {core.DeviceGamepad, "A"},
	} {
		p.Device = tc.dev
		if got := p.Label(m, nil, "interact"); got != tc.want {
			t.Fatal(tc.dev, got)
		}
		drop := "Q" // no default mouse button, so it names the key
		if tc.dev == core.DeviceGamepad {
			drop = "X"
		}
		if got := p.Label(m, nil, "drop"); got != drop {
			t.Fatal("drop binding", tc.dev, got)
		}
	}
	p.Device = core.DeviceKeyboard
	w.keys[platform.KeyQ] = "A"
	if got := p.Label(m, w, "drop"); got != "A" {
		t.Fatal("AZERTY fallback", got)
	}
	w.keys[platform.KeyQ] = " "
	if got := p.Label(m, w, "drop"); got != "Q" {
		t.Fatal("US fallback", got)
	}
	p.Device = core.DeviceGamepad
	m, err := core.ParseActionMap([]byte(`{"contexts":[{"name":"play","bindings":[
 {"device":"keyboard","code":26,"action":"interact"},
 {"device":"gamepad","code":2,"action":"drop"},
 {"device":"mouse","code":1,"action":"interact"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Label(m, nil, "drop"); got != "X" {
		t.Fatal(got)
	}
	if got := p.Label(m, nil, "interact"); got != "W" {
		t.Fatal(got)
	}
	w.keys[platform.KeyW] = "Z"
	if got := p.Label(m, w, "interact"); got != "Z" {
		t.Fatal(got)
	}
	p.Device = core.DeviceMouse
	if got := p.Label(m, w, "interact"); got != "M2" {
		t.Fatal(got)
	}
	if got := p.Label(m, w, "unbound"); got != "" {
		t.Fatal(got)
	}
}

// TestPadPromptLabels: the pad's own names win over the Xbox letters, and
// change nothing for the other devices.
func TestPadPromptLabels(t *testing.T) {
	_, m := start(t)
	p := input.Prompts{Device: core.DeviceGamepad, PadLabel: func(code uint16) string { return map[uint16]string{0: "×"}[code] }}
	if got := p.Label(m, nil, "interact"); got != "×" {
		t.Error(got)
	}
	p.PadLabel = func(uint16) string { return "" }
	if got := p.Label(m, nil, "interact"); got != "A" {
		t.Error("no fallback", got)
	}
	p.PadLabel = func(uint16) string { return "×" }
	p.Device = core.DeviceKeyboard
	if got := p.Label(m, nil, "interact"); got != "E" {
		t.Error("keyboard prompt", got)
	}
}

func TestPromptDeviceSwitch(t *testing.T) {
	a, m := start(t)
	var p input.Prompts
	check := func(want core.InputDevice, events ...core.InputEvent) core.ActionSnapshot {
		t.Helper()
		frame := tick(t, a, events...)
		p.Observe(a.Input().Snapshot())
		if p.Device != want {
			t.Fatalf("events %v got %s want %s", events, p.Device, want)
		}
		return frame
	}
	pad := core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad}
	release := pad
	release.Kind = core.InputRelease
	check(core.DeviceKeyboard, axis(0, .12))
	check(core.DeviceGamepad, axis(0, -.8))
	check(core.DeviceGamepad, core.InputEvent{Kind: core.InputMotion, X: 1, Y: -1}, core.InputEvent{Kind: core.InputPointer, X: 900})
	check(core.DeviceMouse, core.InputEvent{Kind: core.InputMotion, X: 5})
	check(core.DeviceMouse, axis(0, -.79))
	if f := check(core.DeviceKeyboard, key(platform.KeyE)); f.Pressed != m.Action("interact") {
		t.Fatal("label tracking captured the action", f)
	}
	check(core.DeviceGamepad, pad)
	check(core.DeviceGamepad, key(platform.KeyE)) // repeat
	check(core.DeviceMouse, core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse})
	check(core.DeviceMouse, core.InputEvent{Kind: core.InputFocus}, axis(0, .95), pad)
	check(core.DeviceMouse, core.InputEvent{Kind: core.InputFocus, X: 1}, pad, axis(0, .6))
	check(core.DeviceMouse, release, axis(0, 0))
	check(core.DeviceGamepad, axis(0, .6))
	check(core.DeviceKeyboard, up(platform.KeyE), key(platform.KeyE))
	check(core.DeviceGamepad, pad)
	check(core.DeviceMouse, core.InputEvent{Kind: core.InputScroll, Y: 1})
	check(core.DeviceGamepad, core.InputEvent{Kind: core.InputReset}, pad)
	if n := testing.AllocsPerRun(100, func() {
		p.Observe(a.Input().Snapshot())
		if p.Label(m, nil, "interact") != "A" || p.Label(m, nil, "drop") != "X" {
			panic("unexpected labels")
		}
	}); n != 0 {
		t.Fatal("prompt tracking allocated", n)
	}
}
