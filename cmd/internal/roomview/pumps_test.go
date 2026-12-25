package roomview

import (
	"os"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestPumpVisibilityAndRetry(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	sim, err := session.NewStreaming(42, settings.Defaults("en"))
	check(err)
	defer func() { check(sim.Close()) }()
	st := displayStore(t)
	var v View
	check(v.BuildSession(st, sim))
	p := &v.hub
	base := st.Len()
	if p.active || len(p.parts) != 91 || len(p.live) != 0 {
		t.Fatal("entry retained hall", len(p.parts), len(p.live))
	}
	for _, part := range p.parts {
		if _, ok := st.Lookup(part.id); ok {
			t.Fatal("leaked part", part.id)
		}
	}
	// Fail after several successful spawns. The foreign entity and all
	// level-scoped handles must survive, with no partial room on retry.
	foreign, err := st.Spawn(p.parts[17].id)
	check(err)
	if v.syncPumps(st, true) == nil || st.Len() != base+1 || !st.Alive(foreign) || p.active {
		t.Fatal("partial activation")
	}
	check(st.Destroy(foreign))
	f, err := os.Open("../../../testdata/scenarios/refgame/store.json")
	check(err)
	defer f.Close()
	sc, err := autopilot.Parse(f)
	check(err)
	activates := 0
	store := false
	pilot := autopilot.Offline(sim, func(frame session.Frame) error {
		if err := sim.Step(frame); err != nil {
			return err
		}
		before := p.active
		check(v.syncPumps(st, p.needed(sim)))
		if !before && p.active {
			activates++
		}
		if sim.Hall().Door > 0 && !p.active {
			t.Fatal("visible hall missing")
		}
		if sim.Position()[0] > 18 {
			store = true
			if !p.active || !st.Alive(v.stock.doors[1]) {
				t.Fatal("store lost seal")
			}
		}
		return nil
	})
	check(pilot.Run(sc, false))
	if !store || activates != 1 || !p.active {
		t.Fatal(store, activates)
	}
	for range 3 {
		for i, h := range v.pumpHandles() {
			n := p.slots[i]
			if n == 0 || !st.Alive(*h) || st.ID(*h) != p.parts[n-1].id {
				t.Fatal("stale animation handle", i)
			}
		}
		for _, e := range v.pumps {
			if !st.Has(e, gfx.SceneLightComponentID) {
				t.Fatal("missing pump light")
			}
		}
		check(v.syncPumps(st, false))
		if st.Len() != base || !st.Alive(v.fuse) || !st.Alive(v.stock.carried) || !st.Alive(v.cam) {
			t.Fatal("level scope changed")
		}
		check(v.syncPumps(st, true))
		if st.Len() != base+91 {
			t.Fatal("wrong hall entity count", st.Len())
		}
	}
}
