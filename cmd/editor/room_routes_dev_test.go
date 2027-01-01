//go:build dev

package main

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
)

// Exercise the default keyboard bindings, including transitions between
// movement keys. The pilot supplies direction, never analog movement input.
func keyboardRoute(t *testing.T, e *editor, record *session.Recorder) autopilot.Pilot {
	t.Helper()
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	keys := [...]uint16{platform.KeyW, platform.KeyS, platform.KeyD, platform.KeyA, platform.KeyLeftShift, platform.KeyE, platform.KeyQ}
	var held [len(keys)]bool
	p := e.play
	return autopilot.Pilot{Session: p.sim, Step: func(want session.Frame) error {
		// Select the nearest of the eight keyboard directions.
		const threshold = .38268343
		active := [len(keys)]bool{want.Forward > threshold, want.Forward < -threshold, want.Right > threshold, want.Right < -threshold, want.Run, want.Interact || want.Hold, want.Command == session.Drop}
		for i, code := range keys {
			if held[i] == active[i] {
				continue
			}
			kind := core.InputRelease
			if active[i] {
				kind = core.InputPress
			}
			if !app.Input().Push(core.InputEvent{Device: core.DeviceKeyboard, Kind: kind, Code: code}) {
				return fmt.Errorf("key %d rejected", code)
			}
		}
		held = active
		if want.Yaw != 0 && !app.Input().Push(core.InputEvent{Device: core.DeviceMouse, Kind: core.InputMotion, X: want.Yaw / (.0025 * p.prefs.Sensitivity)}) {
			return fmt.Errorf("turn rejected")
		}
		if err := (core.ManualDriver{}).Step(app); err != nil {
			return err
		}
		f := session.Actions(app.MustResource[*core.ActionMap](), *app.MustResource[*core.ActionSnapshot](), p.prefs, false)
		e.pending = append(e.pending, f)
		e.drivePlay()
		if p.failure != nil {
			return p.failure
		}
		if err := record.Step(f); err != nil {
			return err
		}
		return nil
	}}
}

func TestKeyboardRoomRoutes(t *testing.T) {
	for _, name := range []string{"gallery", "store", "maps", "playthrough"} {
		t.Run(name, func(t *testing.T) {
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			file, err := os.Open("../../testdata/scenarios/refgame/" + name + ".json")
			check(err)
			defer file.Close()
			route, err := autopilot.Parse(file)
			check(err)
			if name == "playthrough" {
				// Start at the usual entry spawn, skipping the prologue from
				// the south gate. Keep rooms 4, 5 and 6 in one session.
				if len(route.Steps) < 4 || route.Steps[0].Start != "gate" {
					t.Fatal("unexpected prologue")
				}
				route.Steps = route.Steps[3:]
				for i, step := range route.Steps {
					if step.Assert == "valves-solved" {
						route.Steps = route.Steps[:i+1]
						break
					}
				}
				if route.Steps[len(route.Steps)-1].Assert != "valves-solved" {
					t.Fatal("missing map exit")
				}
			}
			e := playEditor(t)
			unchanged := unchangedAfterStop(t, e)
			check(e.startPlay())
			s := e.play.sim
			headless, err := session.New(s.Header().Seed, e.play.prefs)
			check(err)
			defer func() { check(headless.Close()) }()
			var data bytes.Buffer
			rec, err := headless.Record(&data)
			check(err)
			pilot := keyboardRoute(t, e, rec)
			checkpoints := 0
			var objectives []string
			for i, step := range route.Steps {
				if err := pilot.RunStep(step, true); err != nil {
					t.Fatalf("step %d at tick %d: %v", i+1, s.Tick(), err)
				}
				if step.Checkpoint {
					checkpoints++
					if s.Position() != headless.Position() || s.Hall() != headless.Hall() {
						t.Fatalf("checkpoint %d did not preserve the keeper, inventory or room state", checkpoints)
					}
				}
				switch step.Assert {
				case "pumps", "gallery", "analysed", "valves-solved":
					objectives = append(objectives, step.Assert)
				}
				if s.Tick() != headless.Tick() || s.Hash() != headless.Hash() {
					t.Fatalf("step %d, editor %d/%x headless %d/%x", i+1, s.Tick(), s.Hash(), headless.Tick(), headless.Hash())
				}
			}
			if name == "playthrough" && !slices.Equal(objectives, []string{"pumps", "gallery", "analysed", "valves-solved"}) {
				t.Fatalf("incomplete route: %v", objectives)
			}
			check(rec.Close())
			got, err := session.Replay(&data)
			check(err)
			if checkpoints == 0 || got.Ticks != s.Tick() || got.Hash != s.Hash() {
				t.Fatalf("replay %+v vs Play %d/%x", got, s.Tick(), s.Hash())
			}
			t.Logf("%d checkpoint restores, tick %d, hash %016x", checkpoints, got.Ticks, got.Hash)
			check(e.stopPlay())
			unchanged()
		})
	}
}
