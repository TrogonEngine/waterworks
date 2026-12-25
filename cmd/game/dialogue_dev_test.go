//go:build dev

package main

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func socketRoute(t *testing.T) autopilot.Scenario {
	t.Helper()
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	end := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Assert == "socket" })
	if end < 0 {
		t.Fatal("missing socket waypoint")
	}
	sc.Steps = sc.Steps[:end+1]
	sc.Capture, sc.Mutation = true, nil
	return sc
}

// Reach the socket with the fuse carried. Gamepad south is both the
// Continue key and the physical interaction key in the underlying world.
func TestTenderClientReplay(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	sc := socketRoute(t)
	prefs := settings.Defaults("en")
	s, err := session.NewStreaming(sc.Seed, prefs)
	check(err)
	defer s.Close()
	check(s.UseWindowDriver())
	var recording bytes.Buffer
	rec, err := s.Record(&recording)
	check(err)
	pilot := autopilot.Offline(s, rec.Step)
	check(pilot.Run(sc, false))
	app := core.NewApp()
	c := client{sim: s, app: app, dev: &development{recorder: rec}, click: -1, prefs: prefs}
	check(input.Install(app))
	check(input.InstallMenu(app, func() bool { return c.menu.Screen() != menu.Play }, &c.menuActions))
	check(app.AddSystem(core.FixedUpdate, core.System{
		Name: "client.controls", After: []string{input.SystemName},
		ReadsRes:  core.Types(core.T[*core.InputSnapshot](), core.T[*core.ActionSnapshot]()),
		WritesRes: core.Types(core.T[*core.ActionMap]()), Run: c.tick,
	}))
	check(app.Start())
	defer app.Shutdown()
	step := func() { t.Helper(); check((core.ManualDriver{}).Step(app)); check(c.err) }
	tap := func(device core.InputDevice, code uint16) {
		t.Helper()
		for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
			if !app.Input().Push(core.InputEvent{Device: device, Code: code, Kind: kind, Source: core.SourceAgent}) {
				t.Fatal("input rejected")
			}
		}
		step()
	}
	tap(core.DeviceKeyboard, platform.KeyEnter)
	for range 30 {
		if c.menu.Screen() == menu.Dialogue {
			break
		}
		step()
	}
	if !s.Paused() || s.ActiveDialogue() != session.TenderGreeting || c.menu.Screen() != menu.Dialogue {
		t.Fatal("greeting", s.Tick(), s.Position(), s.TenderPosition())
	}
	simtick := s.SimulationTick()
	tap(core.DeviceKeyboard, platform.KeyE)
	if s.SimulationTick() != simtick || !s.Hall().Carrying {
		t.Fatal("interaction leaked")
	}
	tap(core.DeviceGamepad, 0)
	if s.Paused() || c.menu.Screen() != menu.Play || !s.Hall().Carrying || s.Hall().Pumps {
		t.Fatal("Continue used the fuse")
	}
	tap(core.DeviceKeyboard, platform.KeyE)
	step()
	if !s.Hall().Pumps || s.ActiveDialogue() != session.TenderCode || !s.Paused() || c.menu.Screen() != menu.Dialogue {
		t.Fatal("missing sample code")
	}
	tap(core.DeviceKeyboard, platform.KeyEnter)
	for range 12 {
		step()
	}
	if s.Paused() || c.menu.Screen() != menu.Play || s.ActiveDialogue() != 0 || s.TenderDialogue() != 0 {
		t.Fatal("repeated offer")
	}
	verifySluiceRecording(t, s, rec, &recording)
}
