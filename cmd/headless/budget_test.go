//go:build !nullbackend

package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Keep actual device resources and submissions. Only the driver's
// report and allocation limit are forged, including memory outside God3.
type budgetDevice struct {
	gfx.Device
	limit, extra uint64
	failed       int
	swap         bool
	hideBudget   bool
	sheet        gfx.TextureID
	width        uint32
	swapped      int
}

func (d *budgetDevice) Stats() gfx.DeviceStats {
	s := d.Device.Stats()
	s.HeapBudget = d.limit
	if d.hideBudget {
		s.HeapBudget = 0
	}
	s.HeapUsage = s.Memory.Total() + d.extra
	return s
}

func (d *budgetDevice) CreateTexture(desc *gfx.TextureDesc) (gfx.TextureID, error) {
	s := d.Stats()
	if s.HeapUsage+desc.Bytes() > d.limit {
		d.failed++
		return 0, fmt.Errorf("texture exceeds test heap")
	}
	id, err := d.Device.CreateTexture(desc)
	if err == nil && d.swap && desc.Label == "maps.great" && desc.Format == gfx.FormatBC7RGBAUnormSRGB {
		d.sheet, d.width = id, desc.Width
	}
	return id, err
}

// Swap the outer valve symbols in compressed texture space before the
// driver sees them. A probe satisfied by leftover geometry would miss this.
func (d *budgetDevice) WriteTexture(id gfx.TextureID, mip, layer uint32, data []byte) error {
	if id == d.sheet && d.swap && d.width>>mip >= 64 {
		w := int(d.width>>mip) / 4 // 4x4 BC7 blocks, 16 bytes per block
		h := w / 2
		data = slices.Clone(data)
		for y := h / 4; y < 3*h/4; y++ {
			for dx := -w / 10; dx <= w/10; dx++ {
				a, b := (y*w+w*23/100+dx)*16, (y*w+w*77/100+dx)*16
				for k := range 16 {
					data[a+k], data[b+k] = data[b+k], data[a+k]
				}
			}
		}
		d.swapped++
	}
	return d.Device.WriteTexture(id, mip, layer, data)
}

type budgetPlugin struct {
	core.Plugin
	device budgetDevice
}

func (p *budgetPlugin) Init(app *core.App) error {
	if err := p.Plugin.Init(app); err != nil {
		return err
	}
	p.device.Device = app.MustResource[gfx.Device]()
	app.SetResource[gfx.Device](&p.device)
	return nil
}

// The budget comes from the device's report, never from a constant: an
// integrated GPU shares its memory and has less.
func TestVRAMBudgetFromDevice(t *testing.T) {
	if testing.Short() {
		t.Skip("full software captures")
	}
	skipUnderRace(t)
	t.Run("lectern", testLecternBudget)
	t.Run("playthrough", testPlaythroughBudget)
}

// testPlaythroughBudget draws the whole playthrough on a device that
// reports 384 MiB, most of it taken by other processes. The null device
// keeps the same accounts as a real one; the software one needs far too
// long for these frames.
func testPlaythroughBudget(t *testing.T) {
	const w, h = 1280, 720
	o := headless.Options{Backend: gfx.BackendNull, Width: w, Height: h}
	plugins, err := waterworksPlugins(o)
	if err != nil {
		t.Fatal(err)
	}
	host := &routeHost{file: "../../testdata/scenarios/refgame/playthrough.json"}
	device := &budgetPlugin{Plugin: headless.DevicePlugin(o), device: budgetDevice{limit: 384 << 20, extra: 240 << 20}}
	renderer := render.NewPlugin(render.Config{})
	app := core.NewApp(append(plugins, device, renderer, host)...)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	var peak, tagged uint64
	frames, mapped := 0, 0
	frame := func() {
		t.Helper()
		wd, _ := app.World("route")
		host.view.Stream(wd, host.sim, func(err error) { t.Error(err) })
		if err := errors.Join(app.Frame(time.Second/60), host.presentationErr, renderer.Err()); err != nil {
			t.Fatal(err)
		}
		s := r.Stats()
		frames++
		peak, tagged = max(peak, s.Device.HeapUsage), max(tagged, s.Memory.Total)
		if s.Memory.Budget != 384<<20 || s.Memory.OverBudget != 0 || s.Device.HeapUsage > s.Device.HeapBudget || device.device.failed != 0 {
			t.Fatalf("tick %d: memory %+v, heap %d, %d failed allocations", host.sim.Tick(), s.Memory, s.Device.HeapUsage, device.device.failed)
		}
	}
	host.probe = func(tick uint64, _ session.Hall) bool {
		if tick%4 != 0 {
			return false
		}
		frame()
		// The route does not wait for the map room's textures; a player
		// walks in no faster than the window loads them.
		for end := time.Now().Add(time.Minute); host.view.Streaming(host.sim); {
			if time.Now().After(end) {
				t.Fatalf("tick %d: the view never settled", tick)
			}
			frame()
			time.Sleep(time.Millisecond)
		}
		if host.view.Resident()&roomview.PartMaps != 0 {
			mapped++
		}
		return false
	}
	if _, err := host.capture(app, r, w, h); err != nil {
		t.Fatal(err)
	}
	s := r.Stats()
	t.Logf("%d ticks, %d frames (%d with the maps), tagged peak %d MiB, heap peak %d of 384 MiB, %d mips dropped, %d failed allocations",
		host.sim.Tick(), frames, mapped, tagged>>20, peak>>20, s.Memory.DroppedMips, device.device.failed)
	if mapped == 0 || s.Memory.DroppedMips == 0 {
		t.Fatal("the maps never met the budget")
	}
}

func testLecternBudget(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const w, h = 96, 54
	routeFile := "../../testdata/captures/lectern.json"
	o := headless.Options{Backend: gfx.BackendSoftware, Width: w, Height: h}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: routeFile}
	device := &budgetPlugin{Plugin: headless.DevicePlugin(o), device: budgetDevice{limit: 384 << 20}}
	renderer := render.NewPlugin(render.Config{})
	app := core.NewApp(append(plugins, device, renderer, host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.PrewarmBuiltins())
	packet, err := host.capture(app, r, w, h)
	check(err)
	checkMapArrival(t, host.sim)
	check(renderer.Err())
	before := r.Stats()
	if before.Memory.Budget != 384<<20 || before.Memory.Total >= 382<<20 {
		t.Fatal("unexpected room 6 memory", before.Memory)
	}
	// Simulate a change in available memory after arriving at the lectern.
	device.device.extra = (382 << 20) - before.Memory.Total
	texture := gfx.TextureData{Label: "map pressure", Width: 1024, Height: 1024, Format: gfx.FormatRGBA8Unorm}
	for size := 1024; size > 0; size /= 2 {
		texture.Mips = append(texture.Mips, make([]byte, size*size*4))
	}
	id, err := r.UploadTexture(&texture)
	check(err)
	defer func() { check(r.DestroyTexture(id)) }()
	after := r.Stats()
	if after.Memory.DroppedMips != before.Memory.DroppedMips+1 || after.Memory.OverBudget != 0 || after.Device.HeapUsage > after.Device.HeapBudget || device.device.failed != 0 {
		t.Fatal(after.Memory, after.Device.HeapUsage, device.device.failed)
	}
	check(headless.RenderSettled(r, packet, make([]byte, w*h*4)))
	if device.device.failed != 0 {
		t.Fatal("texture allocation failed on redraw")
	}
	t.Logf("room 6 tick %d, tagged %d -> %d, heap %d / %d, %d mips dropped", host.sim.Tick(), before.Memory.Total, after.Memory.Total, after.Device.HeapUsage, after.Device.HeapBudget, after.Memory.DroppedMips)
}

// refgame.r6.vram-low. Use the same route and camera twice. Enforce
// the cap at the device boundary so a retry after a failed allocation
// cannot pass as a successful preflight.
func TestGoldenMapBudget(t *testing.T) {
	if !slices.Contains(goldenBackends(t), gfx.BackendVulkan) {
		t.Skip("enable Vulkan for room 6")
	}
	const w, h = 320, 180
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	type variant int
	const (
		normal variant = iota
		swapSymbols
		hideBudget
	)
	capture := func(limit uint64, mode variant) *image.NRGBA {
		routeFile := "../../testdata/captures/lectern.json"
		o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h, Debug: os.Getenv("GOD3_GOLDEN_DEBUG") == "1"}
		plugins, err := waterworksPlugins(o)
		check(err)
		host := &routeHost{file: routeFile}
		device := &budgetPlugin{Plugin: headless.DevicePlugin(o), device: budgetDevice{limit: limit, swap: mode == swapSymbols, hideBudget: mode == hideBudget}}
		renderer := render.NewPlugin(render.Config{})
		app := core.NewApp(append(plugins, device, renderer, host)...)
		check(app.Start())
		defer func() { check(app.Shutdown()) }()
		r := app.MustResource[gfx.Renderer]().(*render.Renderer)
		check(r.SetPreset("Default"))
		check(r.PrewarmBuiltins())
		packet, err := host.capture(app, r, w, h)
		check(err)
		checkMapArrival(t, host.sim)
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		check(headless.RenderSettled(r, packet, img.Pix))
		check(renderer.Err())
		s := r.Stats()
		if len(packet.Probes) != 1 || s.ProbeCaptures < 2 {
			t.Fatal("missing map room reflection probe")
		}
		n := s.Memory.Live[gfx.MemTexture]
		swap := mode == swapSymbols
		t.Logf("budget=%d hidden=%t textures=%d total=%d dropped=%d failed=%d", limit, mode == hideBudget, n, s.Memory.Total, s.Memory.DroppedMips, device.device.failed)
		if s.Memory.Total > limit || n > 400<<20 || s.Memory.OverBudget != 0 || device.device.failed != 0 || symbolsInOrder(img) == swap || (swap && device.device.swapped == 0) {
			t.Fatal("map room allocation or valve symbols", s.Memory)
		}
		if mode != hideBudget && s.Memory.Budget != limit {
			t.Fatalf("budget %d, want %d", s.Memory.Budget, limit)
		}
		// A hidden budget leaves the physical test cap intact. The full
		// set happens to fit, so a check for failed allocations alone
		// would miss the loss of the half-heap streaming reserve.
		if limit == 1<<30 || mode == hideBudget {
			if s.Memory.DroppedMips != 0 || n < 146<<20 {
				t.Fatal("missing full map set")
			}
		} else if s.Memory.DroppedMips != 1 || n < 114<<20 || n >= 115<<20 {
			t.Fatal("expected only the largest 32 MiB level to be absent")
		}
		if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" && mode != hideBudget {
			writePNG(t, filepath.Join(dir, fmt.Sprintf("maps-%d-swap-%t.png", limit>>20, swap)), img)
		}
		// Move the active presentation back to the entrance. The outgoing
		// packet must survive until its submission and deferred releases drain.
		outside, err := session.New(42, settings.Defaults("en"))
		check(err)
		defer outside.Close()
		inside := host.sim
		host.sim = outside
		defer func() { host.sim = inside }()
		for range 8 {
			check(app.Frame(time.Second / 60))
			check(host.presentationErr)
			check(renderer.Err())
			check(r.ReadView(0, make([]byte, w*h*4)))
		}
		if after := r.Stats().Memory.Live[gfx.MemTexture]; after >= 1<<20 {
			t.Fatalf("map textures retained after exit: %d", after)
		}
		return img
	}
	full, low := capture(1<<30, normal), capture(256<<20, normal)
	swapped := capture(256<<20, swapSymbols)
	capture(256<<20, hideBudget)
	checkValveRoute(t, low, false)
	checkValveRoute(t, swapped, true)
	d := compareImages(full, low)
	t.Log(d)
	if d.ssim < minSSIM || d.differing > int(float64(len(full.Pix)/4)*maxDiffering) {
		t.Fatal("low map outside tolerance")
	}
}

func checkMapArrival(t *testing.T, s *session.Session) {
	t.Helper()
	h := s.Hall()
	if !h.Gallery.Solved() || h.MapGate != 60 || !s.AtBook() {
		t.Fatalf("invalid room 6 capture at tick %d: dials %v, gate %d, feet %v", s.Tick(), h.Gallery.Dial, h.MapGate, s.Position())
	}
}
