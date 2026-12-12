package session_test

import (
	"fmt"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestPatrol(t *testing.T) {
	t.Run("refgame.r3.patrol", func(t *testing.T) {
		s := start(t, settings.Defaults("en"))
		if err := patrolLaps(t, s); err != nil {
			t.Fatal(err)
		}
		t.Run("swap-waypoints", func(t *testing.T) {
			s := start(t, settings.Defaults("en"))
			s.SwapPatrolStopsForTest()
			err := patrolLaps(t, s)
			if err == nil || s.Visits() != 2 {
				t.Fatalf("expected rejection at the second visit, got %v after %d visits", err, s.Visits())
			}
			t.Logf("rejected at tick %d: %v", s.Tick(), err)
		})
	})
}

func patrolLaps(t *testing.T, s *session.Session) error {
	stops := [...][2]float32{{-6, -31.4}, {0, -31.4}, {6, -31.4}, {6, -37.4}, {0, -37.4}, {-6, -37.4}}
	visits, wait := 0, 0
	var last uint64
	var laps [3]uint64
	n := 0
	for s.Tick() < 8000 && n < 3 {
		advance(t, s, 1, session.Frame{})
		if s.Visits() != visits {
			want := stops[visits%len(stops)]
			got := s.TenderPosition()
			dx, dz := got[0]-want[0], got[2]-want[1]
			if s.Visits() != visits+1 || dx*dx+dz*dz > .05*.05 {
				return fmt.Errorf("visit %d reached %v, want %v", visits+1, got, want)
			}
			if visits%len(stops) < 3 {
				wait = 120
			}
			visits++
		}
		if _, got := s.TenderMotion(); got != wait {
			t.Fatalf("tick %d: gauge wait %d, want %d", s.Tick(), got, wait)
		}
		wait = max(0, wait-1)
		if s.Visits() == (n+1)*6 {
			laps[n] = s.Tick() - last
			last = s.Tick()
			n++
		}
	}
	t.Logf("lap ticks %v", laps)
	if n != 3 {
		t.Fatalf("stalled after %d visits at %v", s.Visits(), s.TenderPosition())
	}
	for _, v := range laps[1:] {
		if v*10 < laps[0]*9 || v*10 > laps[0]*11 {
			t.Fatal("lap drift")
		}
	}
	return nil
}

func TestPathCheckpointInFlight(t *testing.T) {
	s := start(t, settings.Defaults("en"))
	advance(t, s, 1, session.Frame{})
	c, err := s.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	advance(t, s, 400, session.Frame{})
	want := s.Hash()
	for range 2 {
		if err := s.Restore(c); err != nil {
			t.Fatal(err)
		}
		advance(t, s, 400, session.Frame{})
		if want != s.Hash() {
			t.Fatal("path job diverged")
		}
	}
}

func TestPatrolBlocked(t *testing.T) {
	s := atStair(t)
	pilot := autopilot.Pilot{Session: s, Step: s.Step}
	for _, p := range [][2]float32{{1.3, -6.3}, {1.3, -20.25}, {.55, -21}, {.55, -26}, {3, -31.4}} {
		if err := pilot.Walk(p[0], p[1], true, 500); err != nil {
			t.Fatal(err)
		}
	}
	start := s.Visits()
	for range 3000 {
		advance(t, s, 1, session.Frame{})
		if s.Position().Sub(s.TenderPosition()).Len() < .599 {
			t.Fatal("capsules overlap")
		}
		if s.Replans() > 0 && s.Visits() > start+6 {
			return
		}
	}
	t.Fatalf("visits=%d replans=%d pos=%v", s.Visits(), s.Replans(), s.TenderPosition())
}
