package sound

import (
	"fmt"
	"os"
	"slices"
	"testing"

	a "github.com/trogonengine/trogon/core/contracts/audio"
	audio "github.com/trogonengine/trogon/mixer"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type voiceStats struct {
	maxMixed, steals  int
	walkSteals        int
	walkSeconds       float64
	missed            string
	dropped, underrun uint64
}

// runVoices wakes the depot, listens at five positions and walks slowly
// down the centre aisle, mixing every tick offline.
func runVoices(t *testing.T, limit int, hysteresis bool) voiceStats {
	t.Helper()
	p := settings.Defaults("en")
	sim, err := session.New(7, p)
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	f, err := os.Open("../../testdata/scenarios/refgame/wake.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	mixer := audio.New(a.Format{Rate: 48000, Channels: 2}, limit)
	mixer.SetStealHysteresis(hysteresis)
	s := New(mixer)
	var st voiceStats
	var frame [1600]float32
	check := false
	pilot := autopilot.Pilot{Session: sim, Step: func(f session.Frame) error {
		if err := sim.Step(f); err != nil {
			return err
		}
		s.Update(sim, p)
		mixer.Render(frame[:])
		st.maxMixed = max(st.maxMixed, mixer.Mixed())
		if check && st.missed == "" {
			// The three nearest tenders are always mixed.
			ear := Listener(sim).Position
			order := make([]int, session.DepotTenders)
			for i := range order {
				order[i] = i
			}
			dist := func(i int) float32 { return sim.DepotTenderPosition(i).Sub(ear).Len() }
			slices.SortFunc(order, func(x, y int) int {
				if dist(x) < dist(y) {
					return -1
				}
				return 1
			})
			for _, i := range order[:3] {
				if !mixer.Audible(TenderVoice(i)) {
					st.missed = fmt.Sprintf("tender %d, %.1f m away, silent at %v on tick %d", i, dist(i), ear, sim.Tick())
				}
			}
		}
		return nil
	}}
	if err := pilot.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	for _, w := range [][2]float32{{7.2, -64.9}, {6, -64.9}, {6, -62.5}} {
		if err := pilot.Walk(w[0], w[1], true, 600); err != nil {
			t.Fatal(err)
		}
	}
	// Let the foreman hand over the crank and walk back to the desk.
	if err := pilot.Wait(240); err != nil {
		t.Fatal(err)
	}
	if !sim.Depot().Crank {
		t.Fatal("no crank")
	}
	check = true
	// Five listening positions, 60 ticks each.
	for _, w := range [][2]float32{{10, -62.5}, {10, -58.15}, {18, -58.15}, {10, -53.15}, {2, -53.15}} {
		if err := pilot.Walk(10, sim.Position()[2], true, 600); err != nil {
			t.Fatal(err)
		}
		if err := pilot.Walk(10, w[1], true, 600); err != nil {
			t.Fatal(err)
		}
		if err := pilot.Walk(w[0], w[1], true, 600); err != nil {
			t.Fatal(err)
		}
		if err := pilot.Wait(60); err != nil {
			t.Fatal(err)
		}
	}
	if err := pilot.Walk(10, -53.15, true, 600); err != nil {
		t.Fatal(err)
	}
	if err := pilot.Walk(10, -62.5, true, 600); err != nil {
		t.Fatal(err)
	}
	// The slow walk down the whole aisle.
	before, start := mixer.Steals(), sim.Tick()
	if err := pilot.Walk(10, -48.2, false, 1200); err != nil {
		t.Fatal(err)
	}
	st.walkSeconds = float64(sim.Tick()-start) / 60
	st.walkSteals = int(mixer.Steals() - before)
	st.steals = int(mixer.Steals())
	st.dropped, st.underrun = mixer.Dropped(), mixer.Starvations()
	return st
}

// refgame.r7.voices: sixty hums want a voice. The mixer keeps 32, steals
// the rest, never loses the nearest tenders and steals at most twice a
// second on the slow walk. Its 5 ms fade is TestVoiceStealHysteresis.
func TestDepotVoices(t *testing.T) {
	check := func(st voiceStats) error {
		switch {
		case st.maxMixed > 32:
			return fmt.Errorf("%d voices mixed", st.maxMixed)
		case st.steals == 0:
			return fmt.Errorf("no voice stolen")
		case st.missed != "":
			return fmt.Errorf("nearest %s", st.missed)
		case float64(st.walkSteals) > 2*st.walkSeconds:
			return fmt.Errorf("%d steals in %.1f s of slow walk", st.walkSteals, st.walkSeconds)
		case st.dropped != 0 || st.underrun != 0:
			return fmt.Errorf("%d dropped commands, %d underruns", st.dropped, st.underrun)
		}
		return nil
	}
	st := runVoices(t, 32, true)
	if err := check(st); err != nil {
		t.Fatal(err)
	}
	t.Logf("refgame.r7.voices: at most %d mixed, %d steals, %d in %.1f s of slow walk (%.2f/s)", st.maxMixed, st.steals, st.walkSteals, st.walkSeconds, float64(st.walkSteals)/st.walkSeconds)
	for _, m := range []struct {
		name       string
		limit      int
		hysteresis bool
	}{{"voice limit 128", 128, true}, {"steal hysteresis off", 32, false}} {
		st := runVoices(t, m.limit, m.hysteresis)
		err := check(st)
		if err == nil {
			t.Fatalf("mutation %q passed", m.name)
		}
		t.Logf("mutation %s fails: %v", m.name, err)
	}
}
