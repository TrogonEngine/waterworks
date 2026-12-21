package session_test

import (
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Rewind after picking up the fuse and take the same steps to the socket.
// The repeated input after completion must not consume a second fuse.
func TestFuseObjectiveCheckpoint(t *testing.T) {
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	route, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	s, err := session.NewStreaming(route.Seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pilot := autopilot.Offline(s, s.Step)
	for i, step := range route.Steps {
		if err := pilot.RunStep(step, false); err != nil {
			t.Fatal(err)
		}
		if step.Assert != "carrying" {
			continue
		}
		at := s.Tick()
		halfway := s.Progress()
		cp, err := s.Checkpoint()
		if err != nil || !halfway.Fuse || halfway.Pumps {
			t.Fatal(halfway, err)
		}
		route.Steps = route.Steps[i+1:]
		finish := func() {
			t.Helper()
			if err := pilot.Run(route, false); err != nil {
				t.Fatal(err)
			}
			done := s.Progress()
			if !done.Pumps || done.Fuse {
				t.Fatal(done)
			}
			advance(t, s, 2, session.Frame{Interact: true})
			if s.Progress() != done {
				t.Fatal("repeated use changed progress")
			}
		}
		finish()
		want := s.Hash()
		if err := s.Restore(cp); err != nil || s.Progress() != halfway {
			t.Fatal("missing item after restore", s.Progress(), err)
		}
		finish()
		if s.Hash() != want {
			t.Fatal("restored route diverged")
		}
		t.Logf("fuse in hand at %d, identical completion after repeated use at %d", at, s.Tick())
		return
	}
	t.Fatal("missing pickup")
}
