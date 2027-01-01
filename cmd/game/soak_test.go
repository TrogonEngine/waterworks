//go:build dev

package main

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/perf"
)

type soakRenderer struct{ gfx.Renderer }

func (soakRenderer) Stats() gfx.RenderStats {
	return gfx.RenderStats{PoseSamples: 1, Lights: gfx.LightStats{Shadowed: 1}}
}

type soakMemory struct{ assets.VRAM }

func (soakMemory) Stats() assets.VRAMStats { return assets.VRAMStats{} }

func TestSoakContinuous(t *testing.T) {
	t.Chdir("../..")
	d := development{}
	d.bench.room = soakPBR
	if err := d.prepareBench(); err != nil {
		t.Fatal(err)
	}
	b := &d.bench
	b.renderer = soakRenderer{}
	b.vram = soakMemory{}
	b.app = core.NewApp()
	if b.runs() != 60 || b.report() == nil {
		t.Fatal("accepted incomplete soak")
	}
	// Model every image, including duplicate updates without presentation.
	const interval = 20 * time.Millisecond
	for n := 0; n <= int((warmup+30*time.Minute)/interval); n++ {
		f := perf.FrameStats{Start: time.Duration(n) * interval, Period: interval}
		b.sample(f, uint64(n+1))
		b.sample(f, uint64(n+1))
	}
	if len(b.results) != 60 || len(b.temps) != 61 {
		t.Fatal(len(b.results), len(b.temps))
	}
	for i, r := range b.results {
		if r["images"] != 1500 || r["images_with_pose"] != 1500 || r["images_with_local_shadows"] != 1500 || r["period_max_ns"] != int64(interval) || r["span_ns"] != int64(measure) {
			t.Fatal(i, r)
		}
	}
}
