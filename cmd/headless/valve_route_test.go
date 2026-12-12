//go:build !nullbackend

package main

import (
	"errors"
	"image"
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Feed the rendered clue back into refgame.r6.valves. Preserve the
// deliberate wrong attempt and all assertions in the recorded walk.
// Only the approach to each subsequent valve depends on the texture.
func checkValveRoute(t *testing.T, img *image.NRGBA, swapped bool) {
	t.Helper()
	order, ok := readValveSymbols(img)
	if !ok {
		t.Fatal("unreadable valve order")
	}
	f, err := os.Open("../../testdata/scenarios/refgame/maps.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	reading := false
	for i, step := range sc.Steps {
		if step.Assert == "valve-reset" {
			reading = true
		}
		if !reading || !step.Interact {
			continue
		}
		if n >= len(order) || i == 0 || sc.Steps[i-1].Walk == nil {
			t.Fatalf("unexpected valve approach at step %d", i)
		}
		sc.Steps[i-1].Walk[0] = session.ValvePosition(order[n])[0]
		n++
	}
	if n != len(order) {
		t.Fatalf("found %d valve interactions", n)
	}
	s, err := session.New(sc.Seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := autopilot.Pilot{Session: s, Step: s.Step}
	err = p.Run(sc, false)
	t.Logf("rendered valves %v, tick %d, result %v", order, s.Tick(), err)
	if swapped {
		var pred *autopilot.PredicateFailure
		v := s.Hall().Valves
		if !errors.As(err, &pred) || pred.Name != "valve-first" || v.Reset == 0 || v.Progress != 0 || v.Gate != 0 {
			t.Fatalf("wrong map should reset at first valve, got %+v, %v", v, err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
}
