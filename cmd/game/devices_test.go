package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/cmd/internal/gamepad"
	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// testPad is an Xbox pad plugged into the gamepad plugin by hand. It sends
// kernel events, so a test covers everything behind the device file.
type testPad struct {
	plugin *gamepad.Plugin
	ready  chan func(gamepad.Event)
	send   func(gamepad.Event)
}

func (p *testPad) Run(ctx context.Context, emit func(gamepad.Event)) error {
	p.ready <- emit
	<-ctx.Done()
	return nil
}

func newTestPad() *testPad {
	p := &testPad{ready: make(chan func(gamepad.Event), 1)}
	p.plugin = gamepad.New(gamepad.Config{Source: p})
	return p
}

// Kernel event types and codes.
const (
	evKey, evAbs = 1, 3
	btnSouth     = 0x130
	absX, absY   = 0, 1
)

// connect plugs the pad in. The App must have started.
func (p *testPad) connect() {
	if p.send == nil {
		p.send = <-p.ready
	}
	d := &gamepad.Device{ID: "pad", Vendor: 0x045e, Abs: 1<<absX | 1<<absY}
	for _, c := range []int{btnSouth, btnSouth + 1} {
		d.Keys[c/64] |= 1 << (c % 64)
	}
	stick := gamepad.AxisRange{Min: -100, Max: 100}
	p.send(gamepad.Event{Kind: gamepad.Connected, Pad: "pad", Device: d, Axes: map[uint16]gamepad.AxisRange{absX: stick, absY: stick}})
}

func (p *testPad) event(typ, code uint16, v int32) {
	p.send(gamepad.Event{Kind: gamepad.Changed, Pad: "pad", Type: typ, Code: code, Value: v})
}

func (p *testPad) disconnect() { p.send(gamepad.Event{Kind: gamepad.Disconnected, Pad: "pad"}) }

// TestPadDisconnectPauses: the first tick after a pad goes away records a
// pause command, and replaying the recorded frames gives the same paused
// game. In the menus a disconnect does nothing, then or later.
func TestPadDisconnectPauses(t *testing.T) {
	pad := newTestPad()
	g := newNullGameWith(t, "en", pad.plugin, nil)
	j, err := save.NewJournal(g.sim, true, g.prefs)
	if err != nil {
		t.Fatal(err)
	}
	g.saves = newSaver(j, t.TempDir(), "test", slog.New(slog.DiscardHandler))
	g.saves.inhibit = nil
	pad.connect()
	g.step()
	pad.disconnect()
	g.step()
	if g.menu.Screen() != menu.Main {
		t.Fatal("a disconnect changed the main menu", g.menu.Screen())
	}
	pad.connect()
	g.key(platform.KeyEnter) // New Game
	start := g.sim.Position()
	pad.event(evAbs, absY, -100)
	for range 30 {
		g.step()
	}
	if g.menu.Screen() != menu.Play || g.sim.Position() == start {
		t.Fatal("the pad does not move the Keeper", g.menu.Screen())
	}
	tick, world := g.sim.Tick(), g.sim.SimulationTick()
	pad.disconnect()
	g.step()
	if g.menu.Screen() != menu.Notice || !g.sim.Paused() || g.sim.Tick() != tick+1 || g.sim.SimulationTick() != world {
		t.Fatalf("one tick after the disconnect: screen %d, paused %v, tick %d to %d, world %d to %d", g.menu.Screen(), g.sim.Paused(), tick, g.sim.Tick(), world, g.sim.SimulationTick())
	}
	for range 30 {
		g.step()
	}
	f := j.Save("test")
	if last := f.Frames[tick]; last.Tick != tick+1 || last.Command != session.Pause || last.Forward != 0 {
		t.Errorf("recorded %+v", last)
	}
	for _, fr := range f.Frames {
		if fr.Command == session.Pause && fr.Tick != tick+1 {
			t.Errorf("another pause at tick %d", fr.Tick)
		}
	}
	r, err := save.Restore(f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Session().Close()
	if !r.Session().Paused() || r.Session().Hash() != g.sim.Hash() || r.Session().Tick() != g.sim.Tick() {
		t.Error("the replayed game differs")
	}
	if g.key(platform.KeyEnter); g.menu.Screen() != menu.Play || g.sim.Paused() {
		t.Errorf("after the message: screen %d, paused %v", g.menu.Screen(), g.sim.Paused())
	}
}

// stickBindings are the menu bindings of the left stick as direction
// buttons.
var stickBindings = map[uint16]string{
	gamepad.ButtonStickUp: "menu.up", gamepad.ButtonStickDown: "menu.down",
	gamepad.ButtonStickLeft: "menu.left", gamepad.ButtonStickRight: "menu.right",
}

// menuBindings returns the game's bindings with the stick's, which it adds
// if the file does not have them yet.
func menuBindings(t *testing.T) *core.ActionMap {
	t.Helper()
	f, err := os.Open("../../game/input/actions.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, c := range cfg["contexts"].([]any) {
		ctx := c.(map[string]any)
		if ctx["name"] != "menu" {
			continue
		}
		ctx["enabled"] = true
		list := ctx["bindings"].([]any)
		have := map[uint16]bool{}
		for _, b := range list {
			if b := b.(map[string]any); b["device"] == "gamepad" {
				have[uint16(b["code"].(float64))] = true
			}
		}
		for code, action := range stickBindings {
			if !have[code] {
				list = append(list, map[string]any{"device": "gamepad", "code": code, "action": action})
			}
		}
		ctx["bindings"] = list
	}
	if data, err = json.Marshal(cfg); err != nil {
		t.Fatal(err)
	}
	m, err := core.ParseActionMap(data)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestNavRepeat: holding the left stick down moves the menu's focus at
// once, again after 400 ms, then steadily, like the d-pad and the arrow
// keys (game/input's TestNavRepeat). A stick already pushed when the menu
// opens moves nothing until it has been centred.
func TestNavRepeat(t *testing.T) {
	c, err := text.Load(loc.Files, "en", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	pad := newTestPad()
	app := core.NewApp(pad.plugin)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	pad.connect()
	m := menuBindings(t)
	var screen menu.Menu
	p := settings.Defaults("en")
	capture := core.InputCapture{Gamepad: true} // the menu is not open yet
	step := func() int {
		t.Helper()
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		screen.Tick(m.Step(app.Input().Snapshot(), capture), m, &p, false, -1)
		return screen.Panel(c, p).Focus
	}
	pad.event(evAbs, absY, 100)
	step()
	capture = core.InputCapture{}
	for range 30 {
		if step() != 0 {
			t.Fatal("a stick held from before the menu moved the focus")
		}
	}
	pad.event(evAbs, absY, 0)
	previous := step()
	pad.event(evAbs, absY, 100)
	var moves []int
	for i := range 60 {
		if focus := step(); focus != previous {
			// Down, or around to the first row. Disabled rows are skipped.
			if focus <= previous && focus != 0 {
				t.Fatalf("tick %d: focus %d to %d", i, previous, focus)
			}
			moves, previous = append(moves, i), focus
		}
	}
	if len(moves) != 8 || moves[0] != 0 || moves[1] != 24 {
		t.Fatalf("focus moved at ticks %v", moves)
	}
	pad.event(evAbs, absY, 0)
	for range 60 {
		if step() != previous {
			t.Fatal("the focus moved with the stick centred")
		}
	}
}
