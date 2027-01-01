package main

import (
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Keep the camera in aisle 6 to submit the racks even while unloading.
// Use two real session positions to drive the same streaming queue as Play.
// Only the view cycles here, not the simulation or a full door traversal.
func TestStoreGPUCycles(t *testing.T) {
	if testing.Short() || !slices.Contains(goldenBackends(t), gfx.BackendVulkan) {
		t.Skip("200 cycles require GOD3_GOLDEN_BACKENDS=vulkan")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const w, h = 320, 180
	routeFile := "../../testdata/captures/aisle6.json"
	o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h, Debug: os.Getenv("GOD3_GOLDEN_DEBUG") == "1"}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: routeFile}
	renderer := render.NewPlugin(render.Config{})
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.PrewarmBuiltins())
	_, err = host.capture(app, r, w, h)
	check(err)
	outside, err := session.New(42, settings.Defaults("en"))
	check(err)
	defer func() { check(outside.Close()) }()
	wd, _ := app.World("route")
	st, _ := world.StoreOf(wd)
	full := st.Len()
	if full < 9000 {
		t.Fatal("store was not loaded", full)
	}
	pixels := make([]byte, w*h*4)
	// Other rooms may change residency in a separate safe point before
	// the store can stream. Count rack changes by their entity IDs.
	layout := host.sim.Inventory()
	racks := &layout.Racks
	perRack := 1 + len(layout.Shelves[0]) + len(layout.Bottles[0])*len(layout.Bottles[0][0])
	rackCount := func() int {
		n := 0
		for _, rack := range racks {
			if _, ok := st.Lookup(rack.ID); ok {
				n++
			}
		}
		return n
	}
	if len(racks) != 12 || len(racks)*perRack < 9000 || rackCount() != len(racks) {
		t.Fatal("missing initial racks", rackCount())
	}
	registry := app.MustResource[assets.Registry]()
	var peakBytes, peakDeferred uint64
	var peakHandles, peakInstances int
	var framesTotal, waits int
	clock := time.Now()
	phase := func(sim *session.Session) int {
		frames, rackFrames := 0, 0
		step := -1
		if sim == host.sim {
			step = 1
		}
		for host.view.Streaming(sim) {
			if frames >= 24 {
				t.Fatal("stream did not settle")
			}
			before, parts, entities := rackCount(), host.view.Resident(), st.Len()
			host.view.Stream(wd, sim, check)
			check(app.Frame(time.Second / 60))
			check(host.presentationErr)
			after := rackCount()
			switch {
			case after-before == step:
				// Measure the rack itself. The outside position also loads
				// scenery that was absent in the store.
				if delta := st.Len() - entities; delta != step*perRack {
					t.Fatal("unexpected rack size", delta, step*perRack)
				}
				rackFrames++
			case frames == 0 && after == before && parts != host.view.Resident():
				// The world transition precedes the individual rack updates.
			default:
				t.Fatal("unexpected streaming transition", frames, before, after, parts, host.view.Resident())
			}
			frames++
		}
		if rackFrames != len(racks) {
			t.Fatal("expected one frame per rack", rackFrames, frames)
		}
		// Flush both packet buffers after the last asset arrives. GPU reads
		// wait for submissions, but deferred frees run at the next frame.
		transitionFrames := frames
		for stable, extra := 0, 0; ; {
			check(app.Frame(time.Second / 60))
			check(host.presentationErr)
			check(renderer.Err())
			frames++
			stable++
			if registry.Pending() != 0 || r.Settled(0).Incomplete {
				stable = 0
			}
			if stable >= 3 {
				check(r.ReadView(0, pixels))
				if r.Stats().DeferredPending == 0 {
					break
				}
			}
			extra++
			if extra >= 60 {
				t.Fatal("streaming assets did not settle", registry.Pending(), r.Settled(0), r.Stats().DeferredPending)
			}
			if stable == 0 {
				time.Sleep(time.Millisecond)
			}
		}
		packet, ok := app.MustResource[*gfx.Packets]().Front()
		if !ok || len(packet.Views) != 1 {
			t.Fatal("missing view")
		}
		framesTotal += frames
		waits += frames - transitionFrames - 3
		peakInstances = max(peakInstances, len(packet.Instances))
		stat := r.Stats()
		peakBytes = max(peakBytes, stat.Memory.Total)
		peakDeferred = max(peakDeferred, stat.DeferredBytes)
		peakHandles = max(peakHandles, stat.Device.Live.Total())
		return len(packet.Instances)
	}
	var initial gfx.MemoryBytes
	var heap [9]uint64
	var empty, emptyInstances, fullInstances int
	var handles gfx.HandleCounts
	for i := 1; i <= 200; i++ {
		if i > 1 {
			n := phase(host.sim)
			if i == 2 {
				fullInstances = n
			}
			if st.Len() != full || n < 9000 || n != fullInstances {
				t.Fatal("missing racks", i, st.Len(), n, fullInstances)
			}
		}
		n := phase(outside)
		if i == 1 {
			empty, emptyInstances = st.Len(), n
		}
		if st.Len() != empty || rackCount() != 0 || n > 1000 || n != emptyInstances {
			t.Fatal("unexpected unloaded scene", i, st.Len(), n, emptyInstances)
		}
		current := r.Stats()
		stats := current.Memory
		if stats.Total == 0 || stats.Total != stats.Live.Total() {
			t.Fatal("untracked allocations", stats)
		}
		if i == 1 {
			initial, handles = stats.Live, current.Device.Live
		}
		if current.Device.Live != handles {
			t.Fatalf("cycle %d live handles %v vs %v", i, current.Device.Live, handles)
		}
		for tag, b := range stats.Live {
			base := initial[tag]
			if b*100 > base*101 || b*100 < base*99 {
				t.Fatalf("cycle %d %s %d vs %d", i, gfx.MemoryTag(tag), b, base)
			}
		}
		if i == 1 || i%25 == 0 {
			runtime.GC()
			runtime.GC()
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			heap[i/25] = ms.HeapAlloc
			dev := current.Device
			t.Logf("sample cycle=%d frames=%d wait_frames=%d elapsed_ms=%d entities=%d instances=%d max_instances=%d "+
				"live_bytes=%d peak_bytes=%d peak_deferred=%d live_handles=%d peak_handles=%d "+
				"driver_bytes=%d driver_budget=%d heap_bytes=%d",
				i, framesTotal, waits, time.Since(clock).Milliseconds(), st.Len(), n, peakInstances,
				stats.Total, peakBytes, peakDeferred, dev.Live.Total(), peakHandles,
				dev.HeapUsage, dev.HeapBudget, ms.HeapAlloc)
		}
	}
	t.Logf("cycles 1 then every 25, %d -> %d entities, heap %v bytes, VRAM %v", full, empty, heap, initial)
	if heap[8]*100 > heap[0]*101 || heap[8]*100 < heap[0]*99 {
		t.Fatal("heap outside 1% of cycle 1")
	}
	runtime.KeepAlive(pixels)
}
