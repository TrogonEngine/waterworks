package main

import (
	"os"
	"slices"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"github.com/trogonengine/waterworks/game/sound"
)

// Every caption a route produces must be a HUD text the client knows;
// an unknown key stops the game.
func TestCaptionsAreHUDTexts(t *testing.T) {
	for _, route := range []string{"maps", "store", "decoys", "foreman", "finale"} {
		s, err := session.NewStreaming(42, settings.Defaults("en"))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		f, err := os.Open("../../testdata/scenarios/refgame/" + route + ".json")
		if err != nil {
			t.Fatal(err)
		}
		sc, err := autopilot.Parse(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		pilot := autopilot.Offline(s, func(frame session.Frame) error {
			before := s.Hall()
			if err := s.Step(frame); err != nil {
				return err
			}
			if key := sound.Changes(before, s.Hall()).Caption(); key != "" && !slices.Contains(objectives, key) {
				t.Fatalf("%s tick %d: caption %q is not a HUD text", route, s.Tick(), key)
			}
			return nil
		})
		if err := pilot.Run(sc, false); err != nil {
			t.Fatal(err)
		}
	}
}
