package session_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func mapRoute(t *testing.T, name string) autopilot.Scenario {
	t.Helper()
	b, err := os.ReadFile("../../testdata/scenarios/refgame/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	sc, err := autopilot.Parse(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func TestMapGateLocked(t *testing.T) {
	// Skip the last dial on the real gallery route. Bypass its final
	// assertion so the character can still attempt the locked passage.
	sc, err := mapRoute(t, "gallery").Mutated()
	if err != nil {
		t.Fatal(err)
	}
	if sc.Steps[len(sc.Steps)-1].Assert != "gallery" {
		t.Fatal("expected gallery endpoint")
	}
	sc.Steps = sc.Steps[:len(sc.Steps)-1]
	s := start(t, settings.Defaults("en"))
	p := autopilot.Pilot{Session: s, Step: s.Step}
	if err := p.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	for _, point := range [][2]float32{{-14, -30}, {-10.6, -30}, {-10.6, -43}} {
		if err := p.Walk(point[0], point[1], true, 400); err != nil {
			t.Fatal(err)
		}
	}
	if !s.MapGateLocked() || s.Hall().Gallery.Solved() {
		t.Fatal("missing locked approach", s.Hall().Gallery)
	}
	for range 120 {
		advance(t, s, 1, session.Frame{Run: true, Forward: 1, Interact: true})
		if s.Position()[2] < -44.13 || s.Hall().MapGate != 0 || !s.MapGateLocked() {
			t.Fatal("crossed locked doorway", s.Position())
		}
	}
	t.Logf("dials %v, blocked at %v", s.Hall().Gallery.Dial, s.Position())
	if s.Position()[2] > -44.09 {
		t.Fatal("did not reach the gate")
	}
	if err := p.Walk(-10.6, -41.5, true, 120); err != nil {
		t.Fatal(err)
	}
	if s.MapGateLocked() {
		t.Fatal("stale prompt")
	}
}
