package roomview

import (
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"os"
	"runtime"
	"testing"
	"uuid"
)

func TestSampleStore(t *testing.T) {
	f, err := os.Open("../../../testdata/scenarios/refgame/store.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	sim, err := session.New(sc.Seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	st := displayStore(t)
	var v View
	if err := v.Build(st, sim.Blocks()); err != nil {
		t.Fatal(err)
	}
	base, peak := st.Len(), st.Len()
	took, unloaded, away := false, false, false
	var count [2]int
	var previous [2]int
	pilot := autopilot.Pilot{Session: sim, Step: func(f session.Frame) error {
		if err := sim.Step(f); err != nil {
			return err
		}
		x := sim.Position()[0]
		h := sim.Hall().Store
		if h.Doors[0] != 0 && h.Doors[1] != 0 {
			t.Fatal("both doors open", f.Tick, h)
		}
		for i, n := range h.Doors {
			if n == 30 && previous[i] < 30 {
				count[i]++
			}
		}
		previous = h.Doors
		if err := v.stock.step(st, sim.Inventory(), x); err != nil {
			return err
		}
		// The yard drops out of view on the way to the store: measure
		// the store against the view without it.
		if err := v.syncDepot(st, sim); err != nil {
			t.Fatal(err)
		}
		if err := v.syncYard(st, sim); err != nil {
			return err
		}
		if !v.yardParts.active && !away {
			away, base = true, st.Len()
		}
		peak = max(peak, st.Len())
		if h.Carry != (uuid.UUID{}) {
			if h.Carry != sim.SampleID() {
				t.Fatal("sample changed", f.Tick)
			}
			if !took {
				if _, ok := st.Lookup(h.Carry); !ok {
					t.Fatal("absent bottle")
				}
				took = true
			}
			if st.Len() == base {
				if _, ok := st.Lookup(h.Carry); ok {
					t.Fatal("bottle retained by rack")
				}
				unloaded = true
			}
		}
		return nil
	}}
	if err := pilot.Run(sc, true); err != nil {
		t.Fatal(err)
	}
	if !away || !took || !unloaded || peak > 10000 || peak-base != 9132 || !sim.Hall().Store.Analysed || count != [2]int{2, 2} {
		t.Fatal(took, unloaded, peak, base, count)
	}
	t.Logf("peak view %d, retained %d, openings %v", peak, base, count)
}

func displayStore(t *testing.T) world.Store {
	t.Helper()
	types := world.NewTypes()
	for _, ct := range append(world.EngineTypes(), world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance()), world.Define[gfx.SceneLight](gfx.DefaultSceneLight()), world.Define[gfx.Sun](gfx.DefaultSun()), world.Define[gfx.Camera](gfx.DefaultCamera())) {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	st := store.NewStore(types)

	return st
}

func TestRackLoadCycles(t *testing.T) {
	if testing.Short() {
		t.Skip("200 full room cycles")
	}
	sim, err := session.New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	st := displayStore(t)
	var v View
	if err := v.Build(st, sim.Blocks()); err != nil {
		t.Fatal(err)
	}
	base := st.Len()
	for cycle := 1; cycle <= 200; cycle++ {
		for _, x := range []float32{15, 8} {
			for range 12 {
				if err := v.stock.step(st, sim.Inventory(), x); err != nil {
					t.Fatal(err)
				}
			}
			st.Propagate()
		}
		if st.Len() != base || v.stock.count != 0 {
			t.Fatal("retained rack", cycle, st.Len())
		}
		if cycle == 1 || cycle%50 == 0 {
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			t.Logf("cycle %d: heap %d B, objects %d", cycle, m.HeapAlloc, m.HeapObjects)
		}
	}
	runtime.KeepAlive(st)
	runtime.KeepAlive(sim)
}
