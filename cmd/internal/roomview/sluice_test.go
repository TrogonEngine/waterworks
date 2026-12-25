package roomview

import (
	"os"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestSluicePresentationLifetime(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open("../../../testdata/scenarios/refgame/slice.json")
	check(err)
	defer f.Close()
	sc, err := autopilot.Parse(f)
	check(err)
	sim, err := session.NewStreaming(sc.Seed, settings.Defaults("en"))
	check(err)
	defer sim.Close()
	st := displayStore(t)
	var v View
	check(v.BuildSession(st, sim))
	base := st.Len()
	pilot := autopilot.Offline(sim, sim.Step)
	check(pilot.Run(sc, false))
	added := sim.Blocks()[v.baseBlocks:]
	if len(added) == 0 {
		t.Fatal("empty room")
	}
	for cycle := range 200 {
		check(v.syncSluice(st, sim.Blocks()))
		if st.Len() != base+len(added)+2*sluiceLampCount {
			t.Fatal(cycle, st.Len(), base)
		}
		for i := range sluiceLampCount {
			if st.Get(v.sluiceLights[2*i+1], gfx.SceneLightComponentID) == nil {
				t.Fatal("missing lamp", cycle, i)
			}
		}
		check(v.syncSluice(st, sim.ResidentBlocks()))
		if st.Len() != base || len(v.sluiceLights) != 0 {
			t.Fatal("presentation leak", cycle, st.Len())
		}
		for _, b := range added {
			if _, ok := st.Lookup(b.ID); ok {
				t.Fatal("mesh still live", cycle, b.ID)
			}
		}
	}
	t.Logf("200 presentation cycles, %d baseline, %d room meshes, %d fixtures", base, len(added), sluiceLampCount)
}
