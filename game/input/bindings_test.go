package input_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/input"
)

func kb(code uint16) input.Button { return input.Button{Code: code} }

func TestDefaultBindingsMatchActionMap(t *testing.T) {
	_, want := start(t)
	got, err := input.DefaultBindings().Compile()
	if err != nil {
		t.Fatal(err)
	}
	// Both maps must give every action the same bit: the client reads the
	// menu's snapshot with the gameplay map.
	names := input.ActionNames()
	for _, name := range append(names[:], "pause", "resume", "activate", "menu.up", "menu.down", "menu.left", "menu.right", "menu.click") {
		if want.Action(name) == 0 || got.Action(name) != want.Action(name) {
			t.Errorf("%s: bit %b, want %b", name, got.Action(name), want.Action(name))
		}
	}
	var p input.Prompts
	for p.Device = range core.DeviceGamepad + 1 {
		for _, name := range names {
			if a, b := p.Label(got, nil, name), p.Label(want, nil, name); a != b {
				t.Errorf("%s on %s: %q, want %q", name, p.Device, a, b)
			}
		}
	}
}

func TestRebindSwapConflict(t *testing.T) {
	b := input.DefaultBindings()
	if other, ok := b.Conflict(input.ActionDrop, kb(platform.KeyE)); !ok || other != input.ActionInteract {
		t.Fatal("conflict not found", other, ok)
	}
	if _, ok := b.Conflict(input.ActionInteract, kb(platform.KeyE)); ok {
		t.Fatal("an action conflicts with itself")
	}
	if err := b.Bind(input.ActionDrop, kb(platform.KeyE)); err != nil {
		t.Fatal(err)
	}
	if b.Keys[input.ActionDrop] != kb(platform.KeyE) || b.Keys[input.ActionInteract] != kb(platform.KeyQ) {
		t.Fatal("not swapped", b.Keys)
	}
	if b.Pads != input.DefaultBindings().Pads {
		t.Fatal("a key changed the gamepad")
	}
}

func TestRebindRejectsReserved(t *testing.T) {
	b := input.DefaultBindings()
	pad := func(code uint16) input.Button { return input.Button{Device: core.DeviceGamepad, Code: code} }
	for _, button := range []input.Button{kb(platform.KeyEscape), kb(227), kb(231), pad(input.PadStart), pad(input.PadGuide), {}} {
		if err := b.Bind(input.ActionRun, button); err == nil {
			t.Error("bound", button)
		}
	}
	if b != input.DefaultBindings() {
		t.Fatal("a refused binding changed something")
	}
}

// Whatever the player binds, Escape and Start still pause, and the menu
// keys still drive every screen.
func TestMenusAlwaysReachable(t *testing.T) {
	b := input.DefaultBindings()
	for i, code := range []uint16{platform.KeyEnter, platform.KeyUp, platform.KeyDown, platform.KeyLeft, platform.KeyRight, platform.KeySpace, platform.KeyTab} {
		if err := b.Bind(i, kb(code)); err != nil {
			t.Fatal(err)
		}
	}
	for i, action := range input.PadActions() {
		if err := b.Bind(action, input.Button{Device: core.DeviceGamepad, Code: uint16([]int{12, 13, 1}[i])}); err != nil {
			t.Fatal(err)
		}
	}
	m, err := b.Compile()
	if err != nil {
		t.Fatal(err)
	}
	for _, pausing := range []core.InputEvent{key(platform.KeyEscape), {Kind: core.InputPress, Device: core.DeviceGamepad, Code: input.PadStart}} {
		a := core.NewApp()
		if err := input.Install(a); err != nil {
			t.Fatal(err)
		}
		*a.MustResource[*core.ActionMap]() = *m
		if err := a.Start(); err != nil {
			t.Fatal(err)
		}
		if f := tick(t, a, pausing); f.Pressed&m.Action("pause") == 0 {
			t.Error("cannot pause with", pausing)
		}
		if err := a.Shutdown(); err != nil {
			t.Fatal(err)
		}
	}
	h := menuApp(t)
	*h.bindings = *m
	for _, dev := range []struct {
		device core.InputDevice
		codes  map[string]uint16
	}{
		{core.DeviceKeyboard, map[string]uint16{"activate": platform.KeyEnter, "menu.up": platform.KeyUp, "menu.down": platform.KeyDown, "menu.left": platform.KeyLeft, "menu.right": platform.KeyRight, "resume": platform.KeyEscape}},
		{core.DeviceGamepad, map[string]uint16{"activate": 0, "menu.up": 12, "menu.down": 13, "menu.left": 14, "menu.right": 15, "resume": input.PadStart}},
	} {
		for name, code := range dev.codes {
			e := core.InputEvent{Kind: core.InputPress, Device: dev.device, Code: code}
			if tick(t, h.app, e); h.ui.Pressed != m.Action(name) {
				t.Errorf("%s on %s: got %b, want %b", name, dev.device, h.ui.Pressed, m.Action(name))
			}
			e.Kind = core.InputRelease
			tick(t, h.app, e)
		}
	}
}

// A settings file from before an action existed still gives it a button,
// unless the player has put that button to other use.
func TestNewActionGetsDefaultBinding(t *testing.T) {
	var b input.Bindings
	if err := json.Unmarshal([]byte(`{"run":{"key":{"device":"keyboard","code":44}},"interact":{"key":{"device":"keyboard","code":20}}}`), &b); err != nil {
		t.Fatal(err)
	}
	want := input.DefaultBindings()
	want.Keys[input.ActionRun] = kb(44)
	want.Keys[input.ActionInteract] = kb(platform.KeyQ)
	want.Keys[input.ActionDrop] = input.Button{} // Q is taken
	if b != want {
		t.Fatalf("got  %+v\nwant %+v", b, want)
	}
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var again input.Bindings
	if err := json.Unmarshal(data, &again); err != nil || again != b {
		t.Fatalf("round trip %v\n%+v\n%s", err, again, data)
	}
	for _, bad := range []string{`{"run":7}`, `{"run":{"key":{"device":"keyboard","code":41}}}`, `{"run":{"key":{"device":"lever","code":4}}}`, `{"run":{"key":{"device":"keyboard","code":60000}}}`, `{"fly":{}}`} {
		if err := json.Unmarshal([]byte(bad), &again); err != nil || again != input.DefaultBindings() {
			t.Error(bad, err, again)
		}
	}
}

func TestApplyWaitsForRelease(t *testing.T) {
	a, m := start(t)
	b := input.DefaultBindings()
	if err := b.Bind(input.ActionRun, kb(platform.KeyF1)); err != nil {
		t.Fatal(err)
	}
	tick(t, a, key(platform.KeyF1)) // the press the prompt took
	if err := input.Apply(m, b, a.Input().Snapshot()); err != nil {
		t.Fatal(err)
	}
	if f := tick(t, a); f.Down&m.Action("run") != 0 {
		t.Fatal("the press that bound the key also used it")
	}
	tick(t, a, up(platform.KeyF1))
	if f := tick(t, a, key(platform.KeyF1)); f.Pressed != m.Action("run") {
		t.Fatal("new binding does nothing", f)
	}
}

func TestStickLook(t *testing.T) {
	a, _ := start(t)
	for _, tc := range []struct{ axis, want float32 }{{0, 0}, {1, 16.6667}, {-.5, -4.16667}} {
		f := tick(t, a, axis(2, tc.axis))
		if d := f.LookX - tc.want; d > .01 || d < -.01 || f.LookY != 0 {
			t.Errorf("stick %g looks %g,%g, want %g", tc.axis, f.LookX, f.LookY, tc.want)
		}
	}
}

func TestButtonLabels(t *testing.T) {
	seen := map[string]uint16{}
	for code := uint16(platform.KeyA); code <= platform.KeyPageUp; code++ {
		label := input.ButtonLabel(nil, kb(code))
		if label == "" {
			t.Errorf("key %d has no label", code)
		}
		if other, ok := seen[label]; ok {
			t.Errorf("keys %d and %d are both %q", other, code, label)
		}
		seen[label] = code
	}
	pads := input.PadActions()
	if !slices.Contains(pads[:], input.ActionDrop) {
		t.Fatal("drop needs a gamepad button")
	}
}
