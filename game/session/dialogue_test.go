package session_test

import (
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Reach the socket through ordinary inputs and wait at the centre gauge
// until the tender comes into range. Leave the fuse in the Keeper's hand.
func meetTender(t *testing.T, s *session.Session, step func(session.Frame) error) {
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
	for i, op := range sc.Steps {
		if op.Assert == "socket" {
			sc.Steps = sc.Steps[:i+1]
			break
		}
	}
	pilot := autopilot.Offline(s, step)
	if err := pilot.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	for range 3000 {
		if s.TenderDialogue() == session.TenderGreeting && s.Position().Sub(s.TenderPosition()).Len() < 1.5 {
			break
		}
		if err := pilot.Wait(1); err != nil {
			t.Fatal(err)
		}
	}
	if s.Target() != session.Socket || !s.Hall().Carrying || s.TenderDialogue() != session.TenderGreeting || s.Paused() {
		t.Fatalf("expected greeting at socket, tick %d keeper %v tender %v", s.Tick(), s.Position(), s.TenderPosition())
	}
	t.Logf("met at tick %d distance %.3f m", s.Tick(), s.Position().Sub(s.TenderPosition()).Len())
}

func TestTenderDialogue(t *testing.T) {
	s := start(t, settings.Defaults("en"))
	reject := func() {
		t.Helper()
		tick, hash := s.Tick(), s.Hash()
		if err := s.Step(session.Frame{Tick: tick + 1, Command: session.BeginDialogue}); err == nil || s.Tick() != tick || s.Hash() != hash {
			t.Fatal("invalid dialogue accepted or advanced")
		}
	}
	reject()
	meetTender(t, s, s.Step)
	before, err := s.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	simTick := s.SimulationTick()
	tender, keeper := s.TenderPosition(), s.Position()
	advance(t, s, 1, session.Frame{Command: session.Pause})
	pauseHash := s.Hash()
	reject()
	if err := s.Restore(before); err != nil {
		t.Fatal(err)
	}
	advance(t, s, 1, session.Frame{Command: session.BeginDialogue})
	if !s.Paused() || s.ActiveDialogue() != session.TenderGreeting || s.TenderDialogue() != 0 || s.Hash() == pauseHash {
		t.Fatal("greeting missing from paused state")
	}
	reject()
	during, err := s.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	hash := s.Hash()
	for range 2 {
		advance(t, s, 40, session.Frame{Forward: 1, Interact: true})
		if s.SimulationTick() != simTick || s.Position() != keeper || s.TenderPosition() != tender || s.Hash() != hash {
			t.Fatal("dialogue advanced world")
		}
		advance(t, s, 1, session.Frame{Command: session.Resume, Interact: true, Yaw: 1})
		if s.Paused() || s.ActiveDialogue() != 0 || s.TenderDialogue() != 0 || !s.Hall().Carrying || s.Hall().Pumps {
			t.Fatal("continue leaked input or offered code early")
		}
		reject()
		advance(t, s, 1, session.Frame{Interact: true})
		if !s.Hall().Pumps || s.TenderDialogue() != session.TenderCode {
			t.Fatal("code unavailable")
		}
		advance(t, s, 1, session.Frame{Command: session.BeginDialogue})
		if s.ActiveDialogue() != session.TenderCode || !s.Paused() {
			t.Fatal("wrong line")
		}
		advance(t, s, 1, session.Frame{Command: session.Resume})
		reject()
		if err := s.Restore(during); err != nil {
			t.Fatal(err)
		}
		if !s.Paused() || s.ActiveDialogue() != session.TenderGreeting || s.Hash() != hash {
			t.Fatal("lost checkpoint line")
		}
	}
	if err := s.Restore(before); err != nil {
		t.Fatal(err)
	}
	advance(t, s, 1, session.Frame{Interact: true})
	if !s.Hall().Pumps || s.TenderDialogue() != session.TenderGreeting {
		t.Fatal("missed first greeting after fuse")
	}
	advance(t, s, 1, session.Frame{Command: session.BeginDialogue})
	advance(t, s, 1, session.Frame{Command: session.Resume})
	if s.TenderDialogue() != session.TenderCode {
		t.Fatal("did not offer second line")
	}
}
