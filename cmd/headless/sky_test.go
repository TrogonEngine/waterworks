//go:build !nullbackend

package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi"
)

// TestGoldenEntrySky exercises the shipping room and its reflection probe.
// A background change alone cannot pass: compare a crop inside the floor.
func TestGoldenEntrySky(t *testing.T) {
	skipUnderRace(t)
	for _, backend := range goldenBackends() {
		if backend != gfx.BackendSoftware && backend != gfx.BackendVulkan {
			continue
		}
		t.Run(string(backend), func(t *testing.T) {
			if backend == gfx.BackendSoftware && (testing.Short() || os.Getenv("GOD3_TEST_ROOM_SOFTWARE") != "1") {
				t.Skip("enable GOD3_TEST_ROOM_SOFTWARE without -short")
			}
			compareEntrySky(t, backend)
		})
	}
}

func compareEntrySky(t *testing.T, backend gfx.Backend) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "spawn.json")
	check(os.WriteFile(path, []byte(`{"schema_version":1,"capture":true,"name":"refgame.r1.sky","seed":42,"world":"play","rooms":["waterworks","sluice","pumps"],"steps":[{"wait":1}]}`), 0600))
	w, h := 640, 360
	cfg := render.Config{}
	if backend == gfx.BackendSoftware {
		w, h = 128, 72
		cfg.ShadowSize, cfg.ProbeSize = 64, 16
	}
	o := headless.Options{Backend: backend, Width: w, Height: h}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: path, streaming: true}
	renderer := render.NewPlugin(cfg)
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.SetPreset("Default"))
	check(r.PrewarmBuiltins())
	p, err := host.capture(app, r, uint32(w), uint32(h))
	check(err)
	sky := roomgi.Daylight(r.EnvironmentSize())
	if p.Environment.IBL != sky || sky == nil || len(p.Probes) != 1 || p.Environment.Irradiance != roomgi.Volume(1) {
		t.Fatal("missing Waterworks lighting")
	}
	t.Logf("%s %s %dx%d, sky %d", backend, r.Caps().Adapter, w, h, sky.Size)
	hash := host.sim.Hash()
	frozen := *p
	draw := func(name string) *image.NRGBA {
		t.Helper()
		frozen.Revision++
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		check(headless.RenderSettled(r, &frozen, img.Pix))
		check(renderer.Err())
		if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" && name != "" {
			writePNG(t, filepath.Join(dir, fmt.Sprintf("entry-%s-%s.png", backend, name)), img)
		}
		return img
	}
	on := draw("sky")
	frozen.Environment.IBL = nil
	off := draw("procedural")
	frozen.Environment.IBL = sky
	repeat := draw("")
	if !bytes.Equal(on.Pix, repeat.Pix) || hash != host.sim.Hash() {
		t.Fatal("restoring HDR changed pixels or simulation")
	}
	// The tile to the right of the Keeper reflects blue daylight.
	box := image.Rect(62, 81, 74, 94)
	diff := lightingDelta(box, on, off)
	t.Logf("%d changed pixels, mean RGB delta %.2f", diff.changed, diff.mean)
	if !skyInFloor(diff, w*h) || skyInFloor(lightingDelta(box, off, on), w*h) {
		t.Fatal("missing HDR contribution")
	}
}

func skyInFloor(d roomGIMeasure, pixels int) bool {
	return d.changed > pixels/2 && d.mean[2] > 4 && d.mean[2]-d.mean[0] > 5
}
