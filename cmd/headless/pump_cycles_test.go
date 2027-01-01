//go:build !nullbackend

package main

import (
	"crypto/sha256"
	"math"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
)

// Start a fresh simulation and presentation for every pump-hall capture.
// Keep the renderer alive so device leaks accumulate across world teardown.
// This is a level restart, complementary to the per-room body cycles.
func TestPumpGPUCycles(t *testing.T) { pumpCycles(t, false) }

// Rewind one world through the running pumps and the entry hall with
// the north door open, then closed. Keep the sluice active throughout.
func TestPumpViewCycles(t *testing.T) { pumpCycles(t, true) }

func pumpCycles(t *testing.T, isolated bool) {
	if os.Getenv("GOD3_TEST_PUMP_CYCLES") != "1" {
		t.Skip("requires an isolated Vulkan process")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const width, height, cycles = 320, 180, 200
	routeFile := "../../testdata/captures/steam.json"
	o := headless.Options{Backend: gfx.BackendVulkan, Width: width, Height: height, Debug: os.Getenv("GOD3_GOLDEN_DEBUG") == "1"}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: routeFile, streaming: true}
	renderer := render.NewPlugin(render.Config{})
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.PrewarmBuiltins())
	pixels := make([]byte, width*height*4)
	var initial gfx.MemoryBytes
	var heap [cycles]float64
	var slopes [gfx.NumMemoryTags]float64
	var mem runtime.MemStats
	var ticks, hash uint64
	var xx, xy float64
	var cycle func(int)
	if isolated {
		var open session.Checkpoint
		found := false
		host.probe = func(_ uint64, h session.Hall) bool {
			if !found && h.Door == 60 && h.OnPlate {
				open, err = host.sim.Checkpoint()
				check(err)
				found = true
			}
			return false
		}
		_, err := host.capture(app, r, width, height)
		check(err)
		if !found || !host.sim.Hall().Pumps {
			t.Fatal("missing route checkpoint")
		}
		ticks, hash = host.sim.Tick(), host.sim.Hash()
		full, err := host.sim.Checkpoint()
		check(err)
		check(host.sim.Restore(open))
		pilot := autopilot.Offline(host.sim, host.sim.Step)
		check(pilot.Walk(0, -1, true, 180))
		check(pilot.Wait(260))
		if host.sim.Hall().Door != 0 || !host.sim.SluiceActive() {
			t.Fatal("entry did not close")
		}
		cold, err := host.sim.Checkpoint()
		check(err)
		wd, _ := app.World("route")
		st, _ := world.StoreOf(wd)
		draw := func() {
			for range 6 {
				host.view.Stream(wd, host.sim, check)
				// Fixed alpha prevents fractional nanoseconds from accumulating
				// into different skinned poses over hundreds of captures.
				check((core.ManualDriver{}).Step(app))
				check(host.presentationErr)
				check(renderer.Err())
			}
			if host.view.Streaming(host.sim) {
				t.Fatal("stream did not settle")
			}
			check(r.ReadView(0, pixels))
		}
		// The route capture left the hall loaded. Start every measured
		// cycle, including the first, from the same unloaded presentation.
		draw()
		baseline := st.Len()
		// At the pump checkpoint the depot replaces the yard. Compare the
		// open and closed entry views to isolate the pump hall itself.
		phases := [...]session.Checkpoint{full, open, cold}
		residents := [...]roomview.Parts{
			roomview.PartSluice | roomview.PartDepot | roomview.PartPumps,
			roomview.PartSluice | roomview.PartYard | roomview.PartPumps,
			roomview.PartSluice | roomview.PartYard,
		}
		// Prime all three presentations before recording pixel references.
		// The initial route capture has never streamed the depot back in.
		for _, cp := range phases {
			check(host.sim.Restore(cp))
			draw()
		}
		var reference [3][32]byte
		var counts [3]int
		cycle = func(i int) {
			for j, cp := range phases {
				check(host.sim.Restore(cp))
				if !host.sim.SluiceActive() || (j == 0 && host.sim.Hash() != hash) {
					t.Fatal("unexpected rewind", i, j)
				}
				draw()
				if got := host.view.Resident(); got != residents[j] {
					t.Fatalf("cycle %d phase %d resident %b, want %b", i+1, j, got, residents[j])
				}
				digest := sha256.Sum256(pixels)
				if i == 0 {
					reference[j] = digest
					counts[j] = st.Len()
				}
				if digest != reference[j] || counts[j] != st.Len() {
					t.Fatalf("cycle %d phase %d entities %d vs %d image %x vs %x", i+1, j, st.Len(), counts[j], digest, reference[j])
				}
			}
			if i == 0 {
				active, absent := reference[0], reference[2]
				t.Logf("pump hall, open entry and closed entry entities %v images %x %x", counts, active, absent)
				if counts[0]-counts[1] != 204 || active == absent || active == reference[1] {
					t.Fatal("expected depot to replace yard and add 204 net entities")
				}
				if counts[2] != baseline || counts[1]-counts[2] != 91 || reference[1] == absent {
					t.Fatal("expected 56 authored meshes, 12 window and roof parts, 9 valve parts, analyser, socket and 12 pump parts")
				}
			}
		}
	} else {
		cycle = func(i int) {
			_, err := host.capture(app, r, width, height)
			check(err)
			// Let the renderer retire replaced instance buffers before sampling.
			for range 5 {
				check(app.Frame(time.Second / 60))
				check(host.presentationErr)
			}
			check(renderer.Err())
			check(r.ReadView(0, pixels))
			packet, ok := app.MustResource[*gfx.Packets]().Front()
			if !ok || len(packet.Views) != 1 {
				t.Fatal("missing pump view")
			}
			if i == 0 {
				ticks, hash = host.sim.Tick(), host.sim.Hash()
			}
			if !host.sim.Hall().Pumps || len(packet.Instances) == 0 || host.sim.Tick() != ticks || host.sim.Hash() != hash {
				t.Fatal("divergent pump capture", i+1)
			}
			wd, ok := app.World("route")
			if !ok {
				t.Fatal("missing route world")
			}
			host.view.Close()
			host.view = roomview.View{}
			check(app.DestroyWorld(wd))
			check(host.sim.Close())
			host.sim = nil
		}
	}
	// The first world rebuilds prime the Vulkan allocator and the command
	// encoder pools. Run an extra sampling interval before measuring heap
	// drift. Check the route hash and live VRAM from the very first frame.
	warmup := 0
	if !isolated {
		warmup = 25
	}
	for iteration := range warmup + cycles {
		cycle(iteration)
		stats := r.Stats().Memory
		if stats.Total == 0 || stats.Total != stats.Live.Total() {
			t.Fatal("untracked VRAM", stats)
		}
		if iteration == 0 {
			initial = stats.Live
		}
		for tag, n := range stats.Live {
			if n*100 > initial[tag]*101 || n*100 < initial[tag]*99 {
				t.Fatalf("cycle %d %s %d vs %d", iteration+1, gfx.MemoryTag(tag), n, initial[tag])
			}
		}
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&mem)
		if iteration < warmup {
			if iteration == 0 || iteration+1 == warmup {
				t.Logf("warmup %d heap %d VRAM %v", iteration+1, mem.HeapAlloc, stats.Live)
			}
			continue
		}
		i := iteration - warmup
		x := float64(i) - float64(cycles-1)/2
		xx += x * x
		for tag, n := range stats.Live {
			slopes[tag] += x * float64(n)
		}
		heap[i] = float64(mem.HeapAlloc)
		xy += x * heap[i]
		if i == 0 || (i+1)%25 == 0 {
			t.Logf("cycle %d heap %.0f VRAM %v", i+1, heap[i], stats.Live)
		}
	}
	for tag, n := range slopes {
		if math.Abs(n/xx)*(cycles-1) > .01*float64(initial[tag]) {
			t.Errorf("%s fitted change >1%%", gfx.MemoryTag(tag))
		}
	}
	drift := (heap[cycles-1] - heap[0]) / heap[0]
	trend := xy / xx * (cycles - 1) / heap[0]
	t.Logf("ticks=%d hash=%016x heap delta=%.4f%% slope=%.1f B/cycle fitted=%.4f%%", ticks, hash, drift*100, xy/xx, trend*100)
	if math.Abs(drift) > .01 || math.Abs(trend) > .01 {
		t.Error("heap endpoint or fitted change >1%")
	}
	runtime.KeepAlive(pixels)
}
