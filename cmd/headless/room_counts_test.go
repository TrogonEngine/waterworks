//go:build !nullbackend

package main

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/perf"
	"github.com/trogonengine/trogon/core/contracts/world"
	diag "github.com/trogonengine/trogon/diagnostics"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/game/session"
)

// Record precisely the submitted commands. No change to batching, culling
// or the driver's features. A draw-indirect command counts once, just as
// in RenderStats.Draws.
type roomDrawDevice struct {
	gfx.Device
	record bool
	list   gfx.CommandList
}

func (d *roomDrawDevice) Submit(l *gfx.CommandList) (gfx.SubmissionIndex, error) {
	idx, err := d.Device.Submit(l)
	if d.record && err == nil {
		d.list = gfx.CommandList{Passes: slices.Clone(l.Passes), Cmds: slices.Clone(l.Cmds)}
	}
	return idx, err
}

type roomDrawPlugin struct {
	core.Plugin
	device roomDrawDevice
}

func (p *roomDrawPlugin) Init(a *core.App) error {
	if err := p.Plugin.Init(a); err != nil {
		return err
	}
	p.device.Device = a.MustResource[gfx.Device]()
	a.SetResource[gfx.Device](&p.device)
	return nil
}

type roomDraws struct {
	main, depth, shadow, post int
	layers                    map[uint32]int
}

func countRoomDraws(l gfx.CommandList) (roomDraws, int) {
	counts := roomDraws{layers: make(map[uint32]int)}
	first := -1
	var pass gfx.RenderPassDesc
	for i, c := range l.Cmds {
		switch c.Op {
		case gfx.OpBeginPass:
			pass = l.Passes[c.Index]
		case gfx.OpDraw, gfx.OpDrawIndexed, gfx.OpDrawIndirect, gfx.OpDrawIndexedIndirect:
			switch {
			case !pass.HasDepth:
				counts.post++
			case pass.Color.Target == 0 && pass.Width == 0 && pass.Height == 0:
				// Shadow layers cover the whole atlas attachment. The main
				// prepass explicitly sets the view dimensions.
				counts.shadow++
				counts.layers[pass.Depth.Layer]++
			case pass.Color.Target == 0:
				counts.depth++
			default:
				if first < 0 {
					first = i
				}
				counts.main++
			}
		}
	}
	return counts, first
}
func (c roomDraws) total() int { return c.main + c.depth + c.shadow + c.post }
func (c roomDraws) check(room, limit int) error {
	if c.main == 0 || c.total() > limit {
		return fmt.Errorf("room %d: %d draws (main=%d prepass=%d shadow=%d colour-only=%d), limit %d", room, c.total(), c.main, c.depth, c.shadow, c.post, limit)
	}
	return nil
}

func TestRoomDrawCounts(t *testing.T) {
	t.Run("null", func(t *testing.T) { measureRoomDraws(t, gfx.BackendNull) })
	for _, backend := range goldenBackends(t) {
		if backend == gfx.BackendSoftware {
			t.Run(string(backend), func(t *testing.T) {
				skipUnderRace(t)
				if os.Getenv("GOD3_TEST_ROOM_SOFTWARE") != "1" {
					t.Skip("set GOD3_TEST_ROOM_SOFTWARE=1 for the slow software interpreter")
				}
				measureRoomDraws(t, backend)
			})
		} else if backend == gfx.BackendVulkan || backend == gfx.BackendDX12 || backend == gfx.BackendMetal {
			t.Run(string(backend), func(t *testing.T) { measureRoomDraws(t, backend) })
		}
	}
}

func measureRoomDraws(t *testing.T, backend gfx.Backend) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w, h := 1280, 720
	if backend == gfx.BackendSoftware {
		w, h = 320, 180
	}
	routeFile := "../../testdata/scenarios/refgame/slice.json"
	o := headless.Options{Backend: backend, Width: w, Height: h}
	plugins, err := waterworksPlugins(o)
	check(err)
	driver := &roomDrawPlugin{Plugin: headless.DevicePlugin(o)}
	renderer := render.NewPlugin(render.Config{})
	host := &routeHost{file: routeFile, streaming: true}
	app := core.NewApp(append(plugins, driver, renderer, host, diag.New(diag.Config{Dir: t.TempDir(), HitchThreshold: -1, HangLimit: -1}))...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.SetPreset("Default"))
	check(r.PrewarmBuiltins())
	// Checkpoint actual first crossings in the shipped route. Rewind only
	// after the meshes have loaded, so skipped uploads cannot pass a budget.
	crossings := []float32{-6, -12, -18, -22, -26, -30}
	var checkpoints []session.Checkpoint
	next := 0
	host.probe = func(_ uint64, _ session.Hall) bool {
		z := host.sim.Position()[2]
		crossed := next < len(crossings) && z <= crossings[next]
		if crossed {
			next++
		}
		// Record every tick after entering the stair on the null device.
		// Hardware and software rasterizers use the fixed crossings.
		if crossed || backend == gfx.BackendNull && z <= -4.5 {
			cp, err := host.sim.Checkpoint()
			check(err)
			checkpoints = append(checkpoints, cp)
		}
		return false
	}
	_, err = host.capture(app, r, uint32(w), uint32(h))
	check(err)
	if next != len(crossings) || !host.sim.Hall().Pumps {
		t.Fatal("incomplete room route", len(checkpoints))
	}
	if backend != gfx.BackendNull {
		final, err := host.sim.Checkpoint()
		check(err)
		checkpoints = append(checkpoints, final)
	}
	wd, _ := app.World("route")
	st, _ := world.StoreOf(wd)
	packets := app.MustResource[*gfx.Packets]()
	stats := app.MustResource[perf.Source]()
	pixels := make([]byte, w*h*4)
	mutated := map[int]bool{}
	var measured, peak [4]int
	t.Logf("%s %s Default %dx%d", r.Caps().Backend, r.Caps().Adapter, w, h)
	for _, cp := range checkpoints {
		check(host.sim.Restore(cp))
		// The route ends in the hub, where the yard's parts are deferred.
		// Rewound to room 2, the yard is in view again: let the view bring
		// it back, then rewind once more so the measured frame is cp's.
		for i := 0; host.view.Streaming(host.sim) && i < 10; i++ {
			host.view.Stream(wd, host.sim, check)
			check((core.ManualDriver{}).Step(app))
			check(host.presentationErr)
		}
		check(host.sim.Restore(cp))
		if !host.sim.SluiceActive() || host.view.Streaming(host.sim) {
			t.Fatal("room or neighbours absent", host.sim.Position())
		}
		packets.Invalidate()
		check((core.ManualDriver{}).Step(app))
		check(host.presentationErr)
		p, ok := packets.Front()
		if !ok || len(p.Views) != 1 || len(p.Instances) == 0 {
			t.Fatal("missing room packet")
		}
		if !r.Settled(p.Revision).Settled {
			check(headless.RenderSettled(r, p, pixels))
			check((core.ManualDriver{}).Step(app))
			check(host.presentationErr)
		}
		before := r.Stats()
		driver.device.record = true
		check((core.ManualDriver{}).Step(app))
		driver.device.record = false
		// Copy the count now. A later Step can reset the same packet for reuse.
		drawn, ok := packets.Front()
		if !ok || len(drawn.Instances) == 0 {
			t.Fatal("missing measured instances")
		}
		instances := len(drawn.Instances)
		check(r.ReadView(0, pixels))
		check(renderer.Err())
		// The next update publishes the preceding draw to perf.stats.
		check((core.ManualDriver{}).Step(app))
		sample := stats.Stats()
		after := sample.Render
		list := driver.device.list
		c, first := countRoomDraws(list)
		if sample.Last.Draws != uint64(c.total()) || after.Frames != before.Frames+1 || first < 0 || uint64(c.total()) != after.Draws-before.Draws || after.SkippedDraws != before.SkippedDraws || after.Shaders.ErrorDraws != before.Shaders.ErrorDraws {
			t.Fatal("invalid draw sample", c, after.Draws-before.Draws)
		}
		room, limit := 2, 60
		if host.sim.Position()[2] < -24.4 {
			room, limit = 3, 400
		}
		if backend != gfx.BackendNull || c.total() > peak[room] {
			t.Logf("room %d tick %d z=%.2f live=%d instances=%d main=%d prepass=%d shadow=%d colour-only=%d all=%d shadowLayers=%v", room, host.sim.Tick(), host.sim.Position()[2], st.Len(), instances, c.main, c.depth, c.shadow, c.post, c.total(), c.layers)
		}
		measured[room]++
		peak[room] = max(peak[room], c.total())
		check(c.check(room, limit))
		if !mutated[room] {
			// Repeat a real draw in a copy of the stream, at the point
			// where its pipeline and bindings were active. Never submit it.
			cmd := list.Cmds[first]
			list.Cmds = slices.Insert(list.Cmds, first, slices.Repeat([]gfx.Command{cmd}, limit+1-c.total())...)
			bad, _ := countRoomDraws(list)
			err := bad.check(room, limit)
			if err == nil || bad.total() != limit+1 || bad.main <= c.main || bad.main > limit {
				t.Fatal("missed draw mutation", bad)
			}
			t.Log("rejected", err)
			mutated[room] = true
		}
	}
	if !mutated[2] || !mutated[3] {
		t.Fatal("missing room samples")
	}
	t.Logf("stair %d samples, peak %d draws, pumps %d samples, peak %d draws", measured[2], peak[2], measured[3], peak[3])
}
