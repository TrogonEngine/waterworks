package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
)

// Use the gameplay camera at spawn. Rendering an identical packet without
// the probe separates its contribution from pose, exposure and camera motion.
func TestGoldenEntryProbe(t *testing.T) {
	if !slices.Contains(goldenBackends(), gfx.BackendVulkan) {
		t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "entry.json")
	check(os.WriteFile(path, []byte(`{"schema_version":1,"capture":true,"name":"refgame.r1.probe","seed":42,"world":"play","rooms":["waterworks","sluice","pumps"],"steps":[{"wait":1}]}`), 0600))
	const w, h = 640, 360
	o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h, Debug: os.Getenv("GOD3_GOLDEN_DEBUG") == "1"}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: path, streaming: true}
	renderer := render.NewPlugin(render.Config{VRAMBudget: 1 << 30})
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.SetPreset("Default"))
	check(r.PrewarmBuiltins())
	p, err := host.capture(app, r, w, h)
	check(err)
	if len(p.Probes) != 1 || p.Probes[0].Probe == 0 {
		t.Fatalf("entry probe missing: %v", p.Probes)
	}
	probes, view := p.Probes, p.Views[0]
	hash := host.sim.Hash()
	capture := func(name string) *image.NRGBA {
		t.Helper()
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		p.Revision++
		check(headless.RenderSettled(r, p, img.Pix))
		check(renderer.Err())
		if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" && name != "" {
			writePNG(t, filepath.Join(dir, name+".png"), img)
		}
		return img
	}
	with := capture("entry-probe")
	before := r.Stats()
	// The HDR environment is uploaded. Only the local reflection uses a capture.
	if p.Environment.IBL == nil || before.ProbeCaptures < 1 || before.Memory.OverBudget != 0 || before.Memory.Total > 1<<30 {
		t.Fatalf("captures=%d memory=%+v", before.ProbeCaptures, before.Memory)
	}
	// Compare identical steady draws after the one-time capture.
	steady := func() (uint64, time.Duration) {
		t.Helper()
		const frames = 8
		pixels := make([]byte, w*h*4)
		first := r.Stats()
		start := time.Now()
		for range frames {
			check(r.Render(p))
		}
		check(r.ReadView(0, pixels))
		elapsed := time.Since(start)
		return (r.Stats().Draws - first.Draws) / frames, elapsed / frames
	}
	p.Probes = nil
	without := capture("entry-no-probe")
	baseDraws, baseTime := steady()
	p.Probes = probes
	restored := capture("")
	if !bytes.Equal(with.Pix, restored.Pix) {
		t.Fatalf("entry capture changed after restoring the same probe")
	}
	changed := 0
	for i := 0; i < len(with.Pix); i += 4 {
		for j := range 3 {
			d := int(with.Pix[i+j]) - int(without.Pix[i+j])
			if d > 4 || d < -4 {
				changed++
				break
			}
		}
	}
	if changed < w*h/100 {
		t.Fatalf("only %d pixels respond to probe", changed)
	}
	draws, elapsed := steady()
	last := r.Stats()
	if host.sim.Hash() != hash || p.Views[0] != view || last.ProbeCaptures != before.ProbeCaptures || last.Memory.OverBudget != 0 || last.Memory.Total > 1<<30 {
		t.Fatal("probe recaptured, exceeded budget or changed camera or simulation")
	}
	t.Logf("%s changed=%d/%d captures=%d tracked=%d steady draws without/with=%d/%d means=%v/%v", r.Caps().Adapter, changed, w*h, last.ProbeCaptures, last.Memory.Total, baseDraws, draws, baseTime, elapsed)
	if draws > baseDraws {
		t.Error("probe added steady draw calls")
	}
}
