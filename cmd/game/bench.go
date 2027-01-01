//go:build dev

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/perf"
	diag "github.com/trogonengine/trogon/diagnostics"
	"github.com/trogonengine/trogon/render/window"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

const warmup = 10 * time.Second
const measure = 30 * time.Second

const soakPBR = "refgame.soak.pbr"

func (b *benchRun) runs() int {
	if b.traversal != nil {
		return 1
	}
	if b.room == soakPBR {
		return 60
	}
	return 3
}

type benchRun struct {
	traversal          *traversal
	hold               time.Duration
	uncapped           bool // present without waiting, so intervals show the cost of a frame
	preset             string
	renderer           gfx.Renderer
	animated, shadowed int64

	stress                    *session.GalleryStress
	room                      string
	app                       *core.App
	win                       *window.Plugin
	caps                      gfx.Caps
	vram                      assets.VRAM
	initialized               bool
	input, updates, drawTimes []int64
	yaw                       float64
	startSample               time.Duration
	started, previous         time.Duration
	images                    uint64
	periods, ticks, draws     []int64
	histogram                 map[int]int
	results                   []map[string]int64
	histograms                []map[int]int
	temps                     []string
	startGC                   []uint64
}

func (d *development) prepareBench() error {
	traverse := d.bench.room == "refgame.slice" || d.bench.room == "refgame.r5.find"
	if d.bench.hold < 0 || (d.bench.hold != 0 && !traverse) {
		return fmt.Errorf("-bench-hold requires a live traversal and a nonnegative duration")
	}
	if d.preview != "" || d.demo || d.stretch || (d.record != "" && !traverse) || d.replay != "" || d.scenario != "" || d.seconds != 0 {
		return fmt.Errorf("-bench requires an independent session")
	}
	room, err := strconv.Atoi(d.bench.room)
	switch d.bench.room {
	case "refgame.slice":
		room, err = 1, nil
	case "refgame.r5.find":
		room, err = 5, nil
	case soakPBR:
		room, err = 3, nil
	case "refgame.stress.scripts":
		room, err = 4, nil
	}
	if err != nil || room < 1 || room > 8 {
		return fmt.Errorf("-bench expects a room number from 1 through 8, refgame.slice, refgame.r5.find, refgame.soak.pbr or refgame.stress.scripts")
	}
	name := []string{"slice", "slice", "slice", "gallery", "store", "maps", "walk120", "finale"}[room-1]
	f, err := os.Open(filepath.Join("testdata/scenarios/refgame", name+".json"))
	if err != nil {
		return err
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		return err
	}
	if traverse {
		if sc.Name != d.bench.room {
			return fmt.Errorf("bench route mismatch: %s", sc.Name)
		}
		d.route = &sc
		d.bench.traversal = &traversal{hold: d.bench.hold}
		return nil
	}
	switch room {
	case 1:
		sc.Steps = nil
	case 7:
		// The depot: in at the door and down the aisle between the bays.
		idx := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Measure == "walk120" })
		if idx < 0 {
			return fmt.Errorf("missing bench waypoint walk120")
		}
		sc.Steps = sc.Steps[:idx+1]
	case 8:
		// The yard: at the wheel, looking over the reservoir.
		sc.Steps = sc.Steps[:1]
	case 2, 5, 6:
		target := map[int]string{2: "open", 5: "sample", 6: "book"}[room]
		idx := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Assert == target })
		if idx < 0 {
			return fmt.Errorf("missing bench waypoint %s", target)
		}
		sc.Steps = sc.Steps[:idx+1]
		if room == 2 {
			sc.Steps = append(sc.Steps, autopilot.Step{Walk: &[2]float32{0, -5.5}}, autopilot.Step{Walk: &[2]float32{-1.2, -6.3}}, autopilot.Step{Walk: &[2]float32{-1.2, -13}})
		}
	}
	d.route = &sc
	return nil
}

func (d *development) window(w *window.Config, p *settings.Preferences) {
	d.hot.window(w)
	if d.bench.room == "" {
		return
	}
	w.Width, w.Height, w.NoVSync = 1920, 1080, d.bench.uncapped
	*p = settings.Defaults(p.Language)
	p.VSync = !d.bench.uncapped
}
func (d *development) observe(c *diag.Config, w *window.Plugin) {
	c.MeasureUI = d.measureUI
	if d.soak.on() {
		c.OnFrame = d.soak.frame
	}
	if d.bench.room == "" {
		return
	}
	d.bench.win = w
	c.OnFrame = d.bench.frame
	c.OnInputPresent = func(dt time.Duration) {
		if d.bench.previous != 0 {
			d.bench.input = append(d.bench.input, int64(dt))
		}
	}
}

func (b *benchRun) install(a *core.App) error {
	b.app = a
	a.Input().SetAccepted(core.Sources(core.SourceAgent))
	b.periods = make([]int64, 0, 8192)
	b.draws = make([]int64, 0, 8192)
	b.ticks = make([]int64, 0, 8192)
	if err := a.SetTickObserver(func(dt time.Duration) {
		if b.previous != 0 {
			b.ticks = append(b.ticks, int64(dt))
		}
	}); err != nil {
		return err
	}
	return a.AddSystem(core.Update, core.System{Name: "bench.orbit", ReadsRes: core.Types(core.T[gfx.Renderer](), core.T[assets.VRAM]()), Run: func(ctx *core.SystemCtx) {
		if !b.initialized {
			b.initialized = true
			b.vram = ctx.MustResource[assets.VRAM]()
			b.renderer = ctx.MustResource[gfx.Renderer]()
			b.caps = b.renderer.Caps()
		}
		// A complete orbit every 1800 ticks with default mouse sensitivity.
		if n := ctx.Time().Ticks; b.traversal == nil && n > 0 {
			a.Input().PushAt(core.InputEvent{Kind: core.InputMotion, Source: core.SourceAgent, X: float32(n) * (2 * math.Pi / (1800 * .0025))}, time.Now())
		}
	}})
}

func (b *benchRun) frame(f perf.FrameStats) {
	if !b.initialized || len(b.results) >= b.runs() {
		return
	}
	b.sample(f, b.win.Stats().Images)
}
func (b *benchRun) sample(f perf.FrameStats, images uint64) {
	if images == b.images {
		return
	}
	b.images = images
	now := f.Start + f.Period
	if b.started == 0 {
		b.started = now
		b.histogram = map[int]int{}
		b.temps = append(b.temps, temperature())
	}
	if now-b.started < warmup {
		return
	}
	if b.previous == 0 {
		b.previous = now
		b.startSample = now
		b.yaw = 0
		b.startGC = slices.Clone(gcHistogram().Counts)
		return
	}
	if b.room == soakPBR {
		s := b.renderer.Stats()
		if s.PoseSamples > 0 {
			b.animated++
		}
		if s.Lights.Shadowed > 0 {
			b.shadowed++
		}
	}
	b.periods = append(b.periods, int64(now-b.previous))
	if b.traversal != nil {
		b.traversal.presented(now - b.previous)
	}
	b.previous = now
	b.draws = append(b.draws, int64(f.Draws))
	b.histogram[f.Ticks]++
	b.updates = append(b.updates, int64(f.Update))
	b.drawTimes = append(b.drawTimes, int64(f.Draw))
	if b.traversal != nil {
		if !b.traversal.finished(now - b.startSample) {
			return
		}
	} else if now-b.startSample < measure {
		return
	}
	b.finish()
	b.input, b.updates, b.drawTimes = b.input[:0], b.updates[:0], b.drawTimes[:0]
	b.previous = 0
	if b.room != soakPBR {
		b.started = 0
	}
	b.periods, b.ticks, b.draws = b.periods[:0], b.ticks[:0], b.draws[:0]
	if len(b.results) == b.runs() {
		b.app.RequestQuit()
	} else if b.room == soakPBR {
		// No inter-run warmup. Include the reporting work in the next interval.
		b.startSample, b.previous = now, now
		b.animated, b.shadowed = 0, 0
		b.yaw = 0
		b.histogram = map[int]int{}
		b.startGC = slices.Clone(gcHistogram().Counts)
	}
}

func percent(sorted []int64, perMille int) int64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[(len(sorted)*perMille-1)/1000]
}

func summarize(periods, ticks, draws []int64) map[string]int64 {
	r := map[string]int64{"images": int64(len(periods)), "hitches_over_33ms": 0}
	var sum, squares float64
	var paced int64
	for _, p := range periods {
		sum += float64(p)
		squares += float64(p) * float64(p)
		if math.Abs(float64(p)-1e9/60) <= 2e6 {
			paced++
		}
		if p > 33333333 {
			r["hitches_over_33ms"]++
		}
	}
	n := float64(len(periods))
	r["paced_per_mille"] = paced * 1000 / int64(len(periods))
	r["period_stddev_ns"] = int64(math.Sqrt(max(0, squares/n-sum*sum/(n*n))))
	slices.Sort(periods)
	slices.Sort(ticks)
	slices.Sort(draws)
	r["period_p99_ns"] = percent(periods, 990)
	r["period_p999_ns"] = percent(periods, 999)
	r["period_max_ns"] = percent(periods, 1000)
	if len(ticks) > 0 {
		r["tick_p99_ns"] = percent(ticks, 990)
	}
	r["draws_p99"] = percent(draws, 990)
	return r
}

func gcHistogram() *metrics.Float64Histogram {
	m := []metrics.Sample{{Name: "/sched/pauses/total/gc:seconds"}}
	metrics.Read(m)
	return m[0].Value.Float64Histogram()
}
func (b *benchRun) finish() {
	r := summarize(b.periods, b.ticks, b.draws)
	r["span_ns"] = int64(b.previous - b.startSample)
	if b.room == soakPBR {
		r["images_with_pose"] = b.animated
		r["images_with_local_shadows"] = b.shadowed
	}
	if b.traversal != nil {
		b.traversal.metrics(r)
	}
	if b.stress != nil {
		r["live_flicker_scripts"] = int64(b.stress.Live())
	}
	h := gcHistogram()
	var total, count uint64
	for i, c := range h.Counts {
		total += c - b.startGC[i]
	}
	for i, c := range h.Counts {
		count += c - b.startGC[i]
		if total > 0 && count*100 >= total*99 {
			r["gc_p99_lower_ns"] = int64(h.Buckets[i] * 1e9)
			r["gc_p99_upper_ns"] = int64(h.Buckets[i+1] * 1e9)
			break
		}
	}
	r["gc_pauses"] = int64(total)
	r["yaw_milliradians"] = int64(b.yaw * 1000)
	r["input_samples"] = int64(len(b.input))
	for k, v := range map[string][]int64{"input_upper_p99_ns": b.input, "draw_cpu_p99_ns": b.drawTimes, "update_cpu_p99_ns": b.updates} {
		if len(v) > 0 {
			slices.Sort(v)
			r[k] = percent(v, 990)
		}
	}
	mem := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(mem)
	r["heap_bytes"] = int64(mem[0].Value.Uint64())
	if data, err := os.ReadFile("/proc/self/smaps_rollup"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) == 3 && (f[0] == "Pss:" || f[0] == "Rss:") {
				if kb, err := strconv.ParseInt(f[1], 10, 64); err == nil {
					r[strings.ToLower(f[0][:3])+"_bytes"] = kb * 1024
				}
			}
		}
	}
	size := b.renderer.Stats()
	b.preset = size.Preset
	r["scene_samples"] = int64(size.SceneSamples)
	r["vram_budget_bytes"] = int64(size.Memory.Budget)
	r["dropped_mips"] = int64(size.Memory.DroppedMips)
	r["over_budget"] = int64(size.Memory.OverBudget)
	r["internal_width"], r["internal_height"] = int64(size.InternalWidth), int64(size.InternalHeight)
	v := b.vram.Stats()
	r["tagged_vram_bytes"], r["mesh_bytes"], r["texture_bytes"], r["buffer_bytes"], r["render_target_bytes"], r["other_bytes"] = v.Used, v.Meshes, v.Textures, v.Buffers, v.RenderTargets, v.Other
	b.results = append(b.results, r)
	b.histograms = append(b.histograms, b.histogram)
	b.temps = append(b.temps, temperature())
	fmt.Fprintf(os.Stderr, "bench room %s run %d images=%d p99=%v\n", b.room, len(b.results), r["images"], time.Duration(r["period_p99_ns"]))
}

func sysValue(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(data))
}
func temperature() string {
	paths, _ := filepath.Glob("/sys/class/hwmon/hwmon*/temp*_label")
	for _, p := range paths {
		if strings.HasPrefix(sysValue(p), "Package id 0") {
			return sysValue(strings.TrimSuffix(p, "label") + "input")
		}
	}
	return "unknown"
}
func powerSource() string {
	paths, _ := filepath.Glob("/sys/class/power_supply/*/type")
	for _, p := range paths {
		if sysValue(p) == "Mains" && sysValue(filepath.Join(filepath.Dir(p), "online")) == "1" {
			return "mains"
		}
	}
	return "unknown"
}

func (b *benchRun) report() error {
	if len(b.results) != b.runs() {
		return fmt.Errorf("bench stopped after %d of %d runs", len(b.results), b.runs())
	}
	if b.stress != nil {
		for i, r := range b.results {
			if r["live_flicker_scripts"] != 5000 {
				return fmt.Errorf("run %d had %d live flicker scripts", i+1, r["live_flicker_scripts"])
			}
		}
	}
	if b.traversal != nil {
		return b.reportTraversal()
	}
	w := b.win.Stats()
	if b.room == soakPBR {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{
			"room": 3, "test": soakPBR, "informal": true, "warmup_seconds": 10,
			"method": "contiguous post-present update intervals, 30 second bins, scripted camera orbit",
			"gpu":    b.caps.Adapter, "driver": b.caps.Driver, "backend": b.caps.Backend, "preset": b.preset, "width": w.SurfaceW, "height": w.SurfaceH,
			"gogc": os.Getenv("GOGC"), "samples": b.results, "package_millidegrees": b.temps,
		})
	}
	middle := map[string]int64{}
	for k, v := range b.results[0] {
		y, yok := b.results[1][k]
		z, zok := b.results[2][k]
		if yok && zok {
			values := []int64{v, y, z}
			slices.Sort(values)
			middle[k] = values[1]
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"room": b.room, "informal": true, "warmup_seconds": 10, "sample_seconds": 30, "vsync": !b.uncapped,
		"device_type": b.caps.DeviceType.String(), "surface_losses": w.SurfaceLosses,
		"method": "post-present update intervals, individual fixed ticks, scripted motion, input upper bounds",
		"gpu":    b.caps.Adapter, "driver": b.caps.Driver, "backend": b.caps.Backend, "preset": b.preset, "width": w.SurfaceW, "height": w.SurfaceH,
		"governor": sysValue("/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor"), "power": powerSource(), "package_millidegrees_start_end": b.temps,
		"median": middle, "runs": b.results, "ticks_per_image": b.histograms, "unmeasured": []string{"exact present timestamp", "driver VRAM", "door wait", "audio device underruns", "cold start", "light pops"},
	})
}

// A timed camera sweep and a scripted input traversal have no reader.
// Keep the same uninterrupted simulation as the offline planning session.
func (d *development) benchmarking() bool { return d.bench.room != "" || d.soak.on() }
