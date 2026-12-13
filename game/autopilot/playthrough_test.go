package autopilot_test

import (
	"os"
	"testing"
	"time"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// refgame.playthrough: the whole order of play, 8 1 2 3 4 3 5 3 6 3 7 3 2
// 1 8, from the south gate to the credits. The straight run must keep
// at least 50 times real time; a second run saves at the last checkpoint,
// plays on elsewhere, loads that save and finishes with the same hash.
func TestPlaythrough(t *testing.T) {
	sc := readScenario(t, "../../testdata/scenarios/refgame/playthrough.json")
	run := func(save bool) (uint64, uint64, time.Duration) {
		s, err := session.New(sc.Seed, settings.Defaults("en"))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		p := autopilot.Pilot{Session: s, Step: s.Step}
		last := -1
		for i, st := range sc.Steps {
			if st.Checkpoint {
				last = i
			}
		}
		begin := time.Now()
		for i, step := range sc.Steps {
			if err := p.RunStep(step, false); err != nil {
				t.Fatalf("step %d at tick %d: %v", i+1, s.Tick(), err)
			}
			if !save || i != last {
				continue
			}
			c, err := s.Checkpoint()
			if err != nil {
				t.Fatal(err)
			}
			tick, hash := s.Tick(), s.Hash()
			// Play on: walk away from the wheel and hold interact.
			if err := p.Walk(0, 30, true, 600); err != nil {
				t.Fatal(err)
			}
			if err := p.Hold(200); err != nil {
				t.Fatal(err)
			}
			if err := s.Restore(c); err != nil {
				t.Fatal(err)
			}
			if s.Tick() != tick || s.Hash() != hash {
				t.Fatalf("load at tick %d: %d/%x, saved %d/%x", i+1, s.Tick(), s.Hash(), tick, hash)
			}
		}
		if !s.Hall().Yard.Credits() {
			t.Fatal("no credits")
		}
		return s.Tick(), s.Hash(), time.Since(begin)
	}
	n, want, took := run(false)
	speed := float64(n) / 60 / took.Seconds()
	t.Logf("straight: %d ticks (%.0f s of play) in %v, %.0fx real time, hash %016x", n, float64(n)/60, took.Round(time.Millisecond), speed, want)
	if m, got, _ := run(true); m != n || got != want {
		t.Fatalf("save-load run %d/%016x, straight %d/%016x", m, got, n, want)
	}
	// The speed gate is the timing job's, which runs this test on its own
	// (GOD3_TEST_TIMING=1): beside the module's other packages under
	// go test ./... the machine is shared and the figure means little.
	if speed < 50 && os.Getenv("GOD3_TEST_TIMING") == "1" && !raceEnabled {
		t.Fatalf("playthrough ran at %.0fx real time, want at least 50x", speed)
	}
}
