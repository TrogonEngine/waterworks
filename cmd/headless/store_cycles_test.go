package main

import (
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Keep the camera in aisle 6 to submit the racks even while unloading.
// Use two real session positions to drive the same streaming queue as Play.
// Only the view cycles here, not the simulation or a full door traversal.
func TestStoreGPUCycles(t *testing.T) {
	if testing.Short() || !slices.Contains(goldenBackends(), gfx.BackendVulkan) {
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
	phase := func(sim *session.Session) int {
		frames := 0
		for host.view.Streaming(sim) {
			if frames >= 24 {
				t.Fatal("stream did not settle")
			}
			host.view.Stream(wd, sim, check)
			check(app.Frame(time.Second / 60))
			check(host.presentationErr)
			frames++
		}
		if frames != 12 {
			t.Fatal("expected one frame per rack", frames)
		}
		// Flush both packet buffers and read back the completed target.
		for range 3 {
			check(app.Frame(time.Second / 60))
			check(host.presentationErr)
		}
		check(renderer.Err())
		check(r.ReadView(0, pixels))
		packet, ok := app.MustResource[*gfx.Packets]().Front()
		if !ok || len(packet.Views) != 1 {
			t.Fatal("missing view")
		}
		return len(packet.Instances)
	}
	var initial gfx.MemoryBytes
	var heap [9]uint64
	var empty int
	for i := 1; i <= 200; i++ {
		if i > 1 {
			if n := phase(host.sim); st.Len() != full || n < 9000 {
				t.Fatal("missing racks", i, st.Len(), n)
			}
		}
		n := phase(outside)
		if i == 1 {
			empty = st.Len()
		}
		if st.Len() != empty || full-empty < 9000 || n > 1000 {
			t.Fatal("retained racks", i, st.Len(), n)
		}
		stats := r.Stats().Memory
		if stats.Total == 0 || stats.Total != stats.Live.Total() {
			t.Fatal("untracked allocations", stats)
		}
		if i == 1 {
			initial = stats.Live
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
		}
	}
	t.Logf("cycles 1 then every 25, %d -> %d entities, heap %v bytes, VRAM %v", full, empty, heap, initial)
	if heap[8]*100 > heap[0]*101 || heap[8]*100 < heap[0]*99 {
		t.Fatal("heap outside 1% of cycle 1")
	}
	runtime.KeepAlive(pixels)
}
