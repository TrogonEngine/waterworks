package session_test

import (
	"math"
	"testing"

	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func start(t *testing.T, p settings.Preferences) *session.Session {
	t.Helper()
	s, err := session.New(42, p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func TestMoveIntentFromRecordedYaw(t *testing.T) {
	s := start(t, settings.Defaults("en"))
	from := s.Position()
	for i := range 60 {
		f := session.Frame{Tick: uint64(i + 1), Forward: 1}
		if i == 0 {
			f.Yaw = math.Pi / 2
		}
		if err := s.Step(f); err != nil {
			t.Fatal(err)
		}
	}
	delta := s.Position().Sub(from)
	if math.Abs(float64(delta[0]-1.6)) > .001 || math.Abs(float64(delta[1])) > .01 || math.Abs(float64(delta[2])) > .001 {
		t.Fatal(delta)
	}
}

func TestRunSpeedAndCollision(t *testing.T) {
	s := start(t, settings.Defaults("en"))
	origin := s.Position()
	for i := range 120 {
		before := s.Position()
		if err := s.Step(session.Frame{Tick: uint64(i + 1), Right: 1, Run: true}); err != nil {
			t.Fatal(err)
		}
		if dx := s.Position()[0] - before[0]; dx > 4.5/60+.000001 {
			t.Fatalf("tick %d overspeed %f", i, dx*60)
		}
		if i == 29 && math.Abs(float64(s.Position()[0]-origin[0]-2.25)) > .001 {
			t.Fatal(s.Position())
		}
	}
	if x := s.Position()[0]; x < 3.68 || x > 3.701 {
		t.Fatalf("expected capsule at east wall, got %v", s.Position())
	}
}

func TestCheckpointDuringPause(t *testing.T) {
	s := start(t, settings.Defaults("en"))
	step := func(f session.Frame) uint64 {
		t.Helper()
		f.Tick = s.Tick() + 1
		if err := s.Step(f); err != nil {
			t.Fatal(err)
		}
		return s.Hash()
	}
	for range 25 {
		step(session.Frame{Forward: 1, Yaw: .015, Pitch: .003})
	}
	step(session.Frame{Command: session.Pause})
	initial := step(session.Frame{Command: session.Master, Value: .75})
	c, err := s.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if err := start(t, settings.Defaults("en")).Restore(c); err == nil {
		t.Fatal("accepted foreign checkpoint")
	}
	run := func() (h [120]uint64) {
		h[0] = step(session.Frame{Command: session.Music, Value: .125})
		h[1] = step(session.Frame{Command: session.Resume})
		for i := 2; i < len(h); i++ {
			h[i] = step(session.Frame{Right: 1, Yaw: -.01, Run: true})
		}
		return h
	}
	want := run()
	for range 2 {
		if err := s.Restore(c); err != nil {
			t.Fatal(err)
		}
		if !s.Paused() || s.Tick() != 27 || s.Hash() != initial {
			t.Fatal("wrong restored state")
		}
		if got := run(); got != want {
			t.Fatal("state diverged after restore")
		}
	}
}
