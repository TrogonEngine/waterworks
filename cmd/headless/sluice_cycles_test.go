//go:build !nullbackend

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// Rewind between the entry and the open door to rooms 2 and 3. Then traverse the store
// route normally, comparing room 3 to itself with the pumps running.
func TestSluiceGPUCycles(t *testing.T) {
	if testing.Short() || !slices.Contains(goldenBackends(t), gfx.BackendVulkan) {
		t.Skip("requires GOD3_GOLDEN_BACKENDS=vulkan")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open("../../testdata/scenarios/refgame/store.json")
	check(err)
	defer f.Close()
	sc, err := autopilot.Parse(f)
	check(err)
	sc.Capture, sc.Mutation = true, nil
	through := func(name string) autopilot.Scenario {
		t.Helper()
		i := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Assert == name })
		if i < 0 {
			t.Fatalf("missing %s waypoint", name)
		}
		segment := sc
		segment.Steps, sc.Steps = sc.Steps[:i+1], sc.Steps[i+1:]
		return segment
	}
	start := through("powered")
	walk := through("open")
	hub := through("pumps")
	store := through("sample")
	back := sc
	data, err := json.Marshal(start)
	check(err)
	file := filepath.Join(t.TempDir(), "cold.json")
	check(os.WriteFile(file, data, 0600))
	const w, h = 320, 180
	o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h, Debug: os.Getenv("GOD3_GOLDEN_DEBUG") == "1"}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: file, streaming: true}
	renderer := render.NewPlugin(render.Config{})
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.PrewarmBuiltins())
	_, err = host.capture(app, r, w, h)
	check(err)
	wd, _ := app.World("route")
	st, _ := world.StoreOf(wd)
	pixels := make([]byte, w*h*4)
	phase := func(frames int) gfx.MemoryBytes {
		t.Helper()
		for frame := 0; frame < frames+24; frame++ {
			if frame >= frames && !host.view.Streaming(host.sim) {
				break
			}
			host.view.Stream(wd, host.sim, check)
			check(app.Frame(time.Second / 60))
			check(host.presentationErr)
			check(renderer.Err())
		}
		if host.view.Streaming(host.sim) {
			t.Fatal("view still streaming")
		}
		check(r.ReadView(0, pixels))
		stats := r.Stats().Memory
		if stats.Total == 0 || stats.Total != stats.Live.Total() {
			t.Fatal(stats)
		}
		return stats.Live
	}
	base := phase(5)
	var grown uint64
	n := st.Len()
	cold, err := host.sim.Checkpoint()
	check(err)
	pilot := autopilot.Offline(host.sim, host.sim.Step)
	check(pilot.Run(walk, false))
	if !host.sim.SluiceActive() {
		t.Fatal("room never active")
	}
	loaded, err := host.sim.Checkpoint()
	check(err)
	for i := range 200 {
		if i > 0 {
			check(host.sim.Restore(loaded))
		}
		full := phase(5)
		delta := st.Len() - n
		if delta != 62+91 {
			t.Fatal("expected the sluice and pump hall together", delta)
		}
		check(host.sim.Restore(cold))
		empty := phase(5)
		if st.Len() != n || host.sim.SluiceActive() {
			t.Fatal("retained room", i, st.Len(), n)
		}
		if i == 0 || i == 199 {
			t.Logf("cycle %d added %d entities, VRAM before %v loaded %v unloaded %v", i+1, delta, base, full, empty)
		}
		if i == 0 {
			// The first full rooms double the instance buffer to 1,024
			// instances, a size the renderer keeps. Later cycles must not
			// add to it. The return from the store checks that a larger
			// one is trimmed.
			grown = empty[gfx.MemInstance]
			if grown > base[gfx.MemInstance]+64<<10 {
				t.Fatalf("instance memory grew from %d to %d", base[gfx.MemInstance], grown)
			}
		}
		base[gfx.MemInstance] = grown
		for tag, b := range empty {
			if b*100 > base[tag]*105 || b*100 < base[tag]*95 {
				t.Fatalf("cycle %d %s got %d vs %d", i, gfx.MemoryTag(tag), b, base[tag])
			}
		}
	}

	check(host.sim.Restore(loaded))
	phase(5)
	check(pilot.Run(hub, false))
	before := phase(5)
	fullHub := st.Len()
	check(pilot.Run(store, false))
	if host.sim.SluiceActive() {
		t.Fatal("sluice still active in store")
	}
	away := phase(5)
	t.Log("store", st.Len(), before, away)

	if st.Len() < 9000 || away[gfx.MemInstance] <= before[gfx.MemInstance] {
		t.Fatal("inventory did not stream")
	}
	check(pilot.Run(back, false))
	if !host.sim.SluiceActive() || !host.sim.Hall().Store.Analysed {
		t.Fatal("did not return to pumps")
	}
	// Racks unload one per frame. Allow two low-use windows and
	// drain the deferred GPU release queue before reading the counters.
	returned := phase(140)
	t.Log("returned", st.Len(), before, returned)
	if st.Len() != fullHub {
		t.Fatalf("expected %d entities after returning, got %d", fullHub, st.Len())
	}
	for tag, b := range returned {
		if b*100 > before[tag]*105 || b*100 < before[tag]*95 {
			t.Errorf("return %s got %d vs %d", gfx.MemoryTag(tag), b, before[tag])
		}
	}
}
