package save_test

import (
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
)

func readScenario(t testing.TB, name string) autopilot.Scenario {
	t.Helper()
	f, err := os.Open("../../testdata/scenarios/refgame/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func pilot(s *session.Session, step func(session.Frame) error) autopilot.Pilot {
	return autopilot.Pilot{Session: s, Step: step}
}
