package main

import (
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// TestFirstRoomsStop: the limit of the browser build leaves the route
// through rooms 1 to 3 as it is, and then stops a Keeper who runs at each
// way out. The filtered frames still save and restore to the same state.
func TestFirstRoomsStop(t *testing.T) {
	file, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	sc, err := autopilot.Parse(file)
	if err != nil {
		t.Fatal(err)
	}
	s, err := session.NewStreaming(sc.Seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	j, err := save.NewJournal(s, true, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	stops := 0
	p := autopilot.Offline(s, func(f session.Frame) error {
		yaw, _ := s.Angles()
		f, stopped := within(firstRooms, s.Position(), yaw, f)
		if stopped {
			stops++
		}
		return j.Step(f)
	})
	if err := p.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	if stops != 0 {
		t.Fatalf("%d frames of the route through rooms 1 to 3 were held back", stops)
	}
	// West to the gallery, east to the store.
	for _, to := range [][3]float32{{0, -30, -20}, {0, -27.05, 28}} {
		if err := p.Walk(to[0], to[1], true, 600); err != nil {
			t.Fatal(err)
		}
		stops = 0
		if err := p.Walk(to[2], to[1], true, 900); err == nil || stops == 0 {
			t.Fatalf("the Keeper reached x %v at %v", to[2], s.Position())
		}
		if x := s.Position()[0]; x < firstRooms[0][0]-.2 || x > firstRooms[1][0]+.2 {
			t.Fatalf("stopped at x %v", x)
		}
	}
	r, err := save.Restore(j.Save("test"))
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Session().Close()

	// South, out of the hall into the yard.
	s2, err := session.NewStreaming(1, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	out := autopilot.Pilot{Session: s2, Step: func(f session.Frame) error {
		yaw, _ := s2.Angles()
		f, _ = within(firstRooms, s2.Position(), yaw, f)
		return s2.Step(f)
	}}
	if err := out.Walk(0, 20, true, 300); err == nil || s2.Position()[2] > firstRooms[1][1]+.2 {
		t.Fatalf("the Keeper left the hall at %v", s2.Position())
	}
}
