package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// TestPlayCanary plays every scenario in the editor's Play, through the
// queue its window fills, and in a session as the headless build makes it.
// They must agree after every tick, or what an author tries in Play is not
// what ships. go run ./cmd/canary compares the built programs too.
func TestPlayCanary(t *testing.T) {
	if testing.Short() {
		t.Skip("plays every scenario twice")
	}
	files, err := filepath.Glob("../../testdata/scenarios/refgame/*.json")
	if err != nil || len(files) == 0 {
		t.Fatal("no scenarios", err)
	}
	e := playEditor(t)
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".json"), func(t *testing.T) {
			f, err := os.Open(file)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			route, err := autopilot.Parse(f)
			if err != nil {
				t.Fatal(err)
			}
			if err := e.startPlay(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := e.stopPlay(); err != nil {
					t.Error(err)
				}
			}()
			p := e.play
			other, err := session.New(1, settings.Defaults("en")) // Play's seed
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			if start := route.Steps[0].Start; start != "" { // the pilot places only its own session
				if err := other.PlaceKeeper(start); err != nil {
					t.Fatal(err)
				}
			}
			pilot := autopilot.Offline(p.sim, func(f session.Frame) error {
				e.pending = append(e.pending, f)
				e.drivePlay()
				if p.failure != nil {
					return p.failure
				}
				if err := other.Step(f); err != nil {
					return fmt.Errorf("headless session: %w", err)
				}
				if a, b := p.sim.Hash(), other.Hash(); a != b {
					return fmt.Errorf("tick %d: Play has %016x, the headless session %016x", f.Tick, a, b)
				}
				return nil
			})
			if err := pilot.Run(route, false); err != nil {
				t.Fatal(err)
			}
			t.Logf("ticks=%d hash=%016x", p.sim.Tick(), p.sim.Hash())
		})
	}
}
