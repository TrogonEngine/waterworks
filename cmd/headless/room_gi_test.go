//go:build !nullbackend

package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi"
	"github.com/trogonengine/waterworks/game/session"
)

// TestGoldenRoomGI writes review candidates only. Use the normal room
// extractor and change only the irradiance pointer on a frozen packet.
func TestGoldenRoomGI(t *testing.T) {
	skipUnderRace(t)
	for _, backend := range goldenBackends() {
		if backend != gfx.BackendSoftware && backend != gfx.BackendVulkan {
			continue
		}
		t.Run(string(backend), func(t *testing.T) {
			if backend == gfx.BackendSoftware && (testing.Short() || os.Getenv("GOD3_TEST_ROOM_SOFTWARE") != "1") {
				t.Skip("set GOD3_TEST_ROOM_SOFTWARE=1 without -short for the software shader interpreter")
			}
			compareRoomGI(t, backend)
		})
	}
}

func compareRoomGI(t *testing.T, backend gfx.Backend) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w, h := 640, 360
	cfg := render.Config{}
	if backend == gfx.BackendSoftware {
		w, h = 128, 72
		cfg.ShadowSize, cfg.ProbeSize = 64, 16
	}
	routeFile := "../../testdata/scenarios/refgame/slice.json"
	o := headless.Options{Backend: backend, Width: w, Height: h}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &reviewHost{routeHost: routeHost{file: routeFile}}
	renderer := render.NewPlugin(cfg)
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.SetPreset("Default"))
	check(r.PrewarmBuiltins())
	t.Logf("%s %s %dx%d", backend, r.Caps().Adapter, w, h)
	var stops []session.Checkpoint
	host.probe = func(_ uint64, hall session.Hall) bool {
		if len(stops) == 0 && hall.Powered || len(stops) == 1 && host.sim.Position()[2] < -16 {
			cp, err := host.sim.Checkpoint()
			check(err)
			stops = append(stops, cp)
		}
		return false
	}
	_, err = host.capture(app, r, uint32(w), uint32(h))
	check(err)
	if len(stops) != 2 || !host.sim.Hall().Pumps {
		t.Fatal("route did not reach the pumps")
	}
	last, err := host.sim.Checkpoint()
	check(err)
	stops = append(stops, last)
	packets := app.MustResource[*gfx.Packets]()
	type v = mgl32.Vec3
	for i, view := range []struct {
		eye, at v
		fov     float32
	}{
		{v{0, 2, 3.5}, v{0, 1, -1}, 65},
		{v{-1.45, 1.7, -5.1}, v{-1.1, -2.1, -13.4}, 61},
		{v{0, -1, -25.1}, v{0, -1.8, -34.4}, 68},
	} {
		room := i + 1
		check(host.sim.Restore(stops[i]))
		hash := host.sim.Hash()
		host.fixed = headless.Camera(uint32(w), uint32(h), view.eye, view.at, view.fov)
		packets.Invalidate()
		check((core.ManualDriver{}).Step(app))
		check(renderer.Err())
		check(host.presentationErr)
		p, ok := packets.Front()
		volume := roomgi.Volume(room)
		if !ok || len(p.Views) != 1 || p.Views[0] != host.fixed || len(p.Instances) == 0 || volume == nil || p.Environment.Irradiance != volume {
			t.Fatalf("room %d: missing fixed view or wrong volume", room)
		}
		for axis, x := range view.eye {
			if x < volume.Min[axis] || x > volume.Max[axis] {
				t.Fatalf("room %d camera outside volume", room)
			}
		}
		frozen := *p
		draw := func(vol *gfx.IrradianceVolume, name string) *image.NRGBA {
			t.Helper()
			frozen.Environment.Irradiance = vol
			frozen.Revision++
			img := image.NewNRGBA(image.Rect(0, 0, w, h))
			check(headless.RenderSettled(r, &frozen, img.Pix))
			check(renderer.Err())
			if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" && name != "" {
				writePNG(t, filepath.Join(dir, fmt.Sprintf("room%d-gi-%s-%s.png", room, backend, name)), img)
			}
			return img
		}
		on := draw(volume, "on")
		off := draw(nil, "off")
		repeat := draw(volume, "")
		if !bytes.Equal(on.Pix, repeat.Pix) {
			t.Fatalf("room %d: unstable after restoring GI: %v", room, compareImages(on, repeat))
		}
		diff := roomGIDelta(room, on, off)
		t.Logf("room %d tick %d: %d pixels changed, patch mean RGB delta %.2f", room, host.sim.Tick(), diff.changed, diff.mean)
		if !diff.expected(room) || diff.changed < w*h/100 {
			t.Fatalf("room %d: missing expected diffuse bounce", room)
		}
		if roomGIDelta(room, off, on).expected(room) {
			t.Fatalf("room %d: accepted reversed lighting", room)
		}
		check(r.SetPreset("Low"))
		check(r.PrewarmBuiltins())
		low := draw(nil, "")
		mutant := draw(volume, "")
		if !bytes.Equal(low.Pix, mutant.Pix) {
			t.Fatalf("room %d: Low used injected GI: %v", room, compareImages(low, mutant))
		}
		check(r.SetPreset("Default"))
		check(r.PrewarmBuiltins())
		if host.sim.Hash() != hash {
			t.Fatal("capture moved simulation")
		}
	}
}

type roomGIMeasure struct {
	changed int
	mean    [3]float64
}

// The same surfaces are sampled on both backends. Coordinates are
// percentages of the fixed view, with no dependence on a golden file.
func roomGIDelta(room int, on, off *image.NRGBA) roomGIMeasure {
	box := [...]image.Rectangle{
		image.Rect(41, 58, 54, 76), // entry floor in front of the brass plate
		image.Rect(8, 29, 28, 51),  // stair wall below the warm fixtures
		image.Rect(30, 5, 70, 15),  // pump hall ceiling above the machines
	}[room-1]
	return lightingDelta(box, on, off)
}

func lightingDelta(box image.Rectangle, on, off *image.NRGBA) roomGIMeasure {
	w, h := on.Rect.Dx(), on.Rect.Dy()
	patch := image.Rect(box.Min.X*w/100, box.Min.Y*h/100, box.Max.X*w/100, box.Max.Y*h/100)
	var d roomGIMeasure
	for y := range h {
		for x := range w {
			changed := false
			i := on.PixOffset(x, y)
			for j := range 3 {
				delta := int(on.Pix[i+j]) - int(off.Pix[i+j])
				if image.Pt(x, y).In(patch) {
					d.mean[j] += float64(delta)
				}
				changed = changed || delta > 4 || delta < -4
			}
			if changed {
				d.changed++
			}
		}
	}
	for j := range d.mean {
		d.mean[j] /= float64(patch.Dx() * patch.Dy())
	}
	return d
}

func (d roomGIMeasure) expected(room int) bool {
	r, g, b := d.mean[0], d.mean[1], d.mean[2]
	switch room {
	case 1:
		return r-b > 1 // subtle warm bounce on the green tile
	case 2:
		return r > 4 && b < -2 // warm local light replaces cool ambient
	case 3:
		return r < -10 && g < -10 && b < -10 // masonry blocks the sky
	}
	return false
}
