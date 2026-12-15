//go:build dev

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/bits"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/perf"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"github.com/trogonengine/waterworks/cmd/internal/soak"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// The windowed soak (§13 M7.1, §15.5): the real client plays the
// playthrough again and again for a set time. After every loop, standing
// still at the same place, it samples everything that could leak.
const (
	soakRoute = "testdata/scenarios/refgame/playthrough.json"
	// The full run is four hours and 500 room cycles; a shorter one must
	// reach its share.
	soakFull       = 4 * time.Hour
	soakFullCycles = 500
	soakSettle     = 180 // presented images before each sample
	soakTolerance  = .02
	soakPacing     = 1.05
	soakPeriod     = int64(20 * time.Microsecond) // a bucket of frame times: up to 1 s
	soakBytes      = 64                           // a bucket of UI bytes: up to 3 MiB
)

// The caps of the memory third-party layers allocate in a frame (§1, M7.2).
// The GPU layer is measured while the game stands still, when neither the
// simulation nor the engine's render code allocates.
const (
	capUIIdleBytes   = 4 << 10   // in the median frame: nothing on screen changes
	capUIRedrawBytes = 256 << 10 // in 99 of 100 frames: a HUD line changes
	capGPUBytes      = 192 << 10
	capGPUAllocs     = 1200
)

// histogram counts in fixed buckets, so a long run needs no more memory
// than a short one. The last bucket holds everything above the others.
type histogram struct {
	bucket [50001]uint32
	n      int
}

func (h *histogram) add(v, width int64) {
	h.bucket[min(max(v/width, 0), int64(len(h.bucket)-1))]++
	h.n++
}

// quantile returns the upper edge of the bucket that holds it.
func (h *histogram) quantile(perMille int, width int64) int64 {
	left := (h.n*perMille + 999) / 1000
	for i, c := range h.bucket {
		if left -= int(c); left <= 0 && h.n > 0 {
			return int64(i+1) * width
		}
	}
	return 0
}

// soakSample holds what must stay flat, by name, after one loop.
type soakSample struct {
	At     time.Duration    `json:"at_ns"`
	Cycles int              `json:"room_cycles"`
	Load   string           `json:"load"` // of the machine, to judge timings by
	Flat   map[string]int64 `json:"flat"`
}

type windowSoak struct {
	length time.Duration
	speed  int

	client   *client
	route    autopilot.Scenario
	start    session.Checkpoint
	restored bool
	frames   chan session.Frame // from the pilot
	stepped  chan error         // to the pilot
	ended    chan error         // the pilot's result
	playing  bool
	settle   uint64 // sample once this many images were presented
	begin    time.Time
	resident roomview.Parts
	cycles   int
	samples  []soakSample
	quarters [4]histogram
	ui       histogram                              // bytes a frame, with -measure-ui
	still    struct{ frames, allocs, bytes uint64 } // standing, without the UI
	skip     bool                                   // the next frame holds the sample's own work
	allocs   uint64
	bytes    uint64
	n        uint64
	startGC  []uint64
	done     bool
}

func (w *windowSoak) on() bool { return w.length > 0 }

func (w *windowSoak) flags(fs *flag.FlagSet) {
	fs.DurationVar(&w.length, "soak", 0, "loop the playthrough in the window for this long and check that nothing leaks (4h for the release run)")
	fs.IntVar(&w.speed, "soak-speed", 1, "simulation ticks a -soak plays per client tick")
}

func (w *windowSoak) prepare() error {
	if w.length < 0 || w.speed < 1 || w.speed > 16 {
		return errors.New("-soak needs a positive duration and -soak-speed from 1 to 16")
	}
	f, err := os.Open(soakRoute)
	if err != nil {
		return err
	}
	defer f.Close()
	w.route, err = autopilot.Parse(f)
	return err
}

func (w *windowSoak) install(app *core.App, c *client) error {
	w.client = c
	app.Input().SetAccepted(core.Sources(core.SourceAgent))
	started := false
	return app.AddSystem(core.Update, core.System{Name: "soak.watch", After: []string{"client.menu"}, Run: func(*core.SystemCtx) {
		if c.loading != nil {
			return
		}
		if !started {
			started = true
			w.begin = time.Now()
			w.startGC = slices.Clone(gcHistogram().Counts)
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				app.Input().Push(core.InputEvent{Source: core.SourceAgent, Kind: kind, Code: platform.KeyEnter})
			}
		}
		now := c.room.Resident()
		w.cycles += bits.OnesCount8(uint8(w.resident &^ now))
		w.resident = now
	}})
}

// step replaces the player's frame with the pilot's. The pilot runs on its
// own goroutine and only while this one waits for it; the live loader
// still decides when a room arrives.
func (w *windowSoak) step(s *session.Session, f session.Frame) error {
	if w.client.menu.Screen() != menu.Play {
		return s.Step(f)
	}
	command := f.Command
	if command != session.ActivateSluice {
		command = session.None
	}
	for range w.speed {
		if _, waiting := s.PendingRoom(); waiting && command == session.None {
			// The pilot was planned for a room that is there at once. Stand
			// still until the loader's worker delivers it.
			if err := s.Step(session.Frame{Tick: s.Tick() + 1}); err != nil {
				return err
			}
			continue
		}
		next, err := w.next(s)
		if err != nil || w.done {
			return err
		}
		next.Tick = s.Tick() + 1
		if command != session.None && next.Command == session.None {
			next.Command, command = command, session.None
		}
		err = s.Step(next)
		if w.playing {
			w.stepped <- err
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *windowSoak) next(s *session.Session) (session.Frame, error) {
	if !w.playing {
		// The renderer gives memory back some frames after the last use.
		if w.client.window.Stats().Images < w.settle {
			return session.Frame{}, nil
		}
		if w.restored {
			if err := w.sample(); err != nil || w.done {
				return session.Frame{}, err
			}
			if err := s.Restore(w.start); err != nil {
				return session.Frame{}, err
			}
		} else {
			var err error
			if w.start, err = s.Checkpoint(); err != nil {
				return session.Frame{}, err
			}
			w.restored = true
		}
		w.frames, w.stepped, w.ended = make(chan session.Frame), make(chan error), make(chan error, 1)
		if err := w.client.loader.group.Go("soak.pilot", func(ctx context.Context) error {
			pilot := autopilot.Pilot{Session: s, Step: func(f session.Frame) error {
				select {
				case w.frames <- f:
					return <-w.stepped
				case <-ctx.Done(): // the window closed during a loop
					return ctx.Err()
				}
			}}
			w.ended <- pilot.Run(w.route, false)
			return nil
		}); err != nil {
			return session.Frame{}, err
		}
		w.playing = true
	}
	select {
	case f := <-w.frames:
		return f, nil
	case err := <-w.ended:
		w.playing = false
		w.settle = w.client.window.Stats().Images + soakSettle
		return session.Frame{}, err
	}
}

func (w *windowSoak) sample() error {
	c := w.client
	r := c.app.MustResource[gfx.Renderer]().Stats()
	st, _ := world.StoreOf(c.view)
	flat := map[string]int64{
		"vram_total":        int64(r.Memory.Total),
		"gpu_objects":       int64(r.Device.Live.Total()),
		"pipelines":         int64(r.Pipelines.Pipelines),
		"level_entities":    int64(st.Len()),
		"goroutines":        int64(runtime.NumGoroutine()),
		"sim_blocks":        int64(len(c.sim.Blocks())),
		"deferred_releases": int64(r.DeferredPending),
	}
	for tag, n := range r.Memory.Live {
		flat["vram_"+gfx.MemoryTag(tag).String()] = int64(n)
	}
	flat["heap"] = int64(soak.LiveHeap())
	// PSS counts the heap's free pages until the runtime returns them,
	// which it does at its own pace.
	debug.FreeOSMemory()
	pss, err := processPSS()
	if err != nil {
		return err
	}
	flat["pss"] = pss
	at := time.Since(w.begin)
	load, _ := os.ReadFile("/proc/loadavg")
	w.samples = append(w.samples, soakSample{At: at, Cycles: w.cycles, Load: strings.TrimSpace(string(load)), Flat: flat})
	fmt.Fprintf(os.Stderr, "soak loop %d at %v: %d room cycles, heap %d, pss %d, vram %d\n", len(w.samples), at.Round(time.Second), w.cycles, flat["heap"], pss, r.Memory.Total)
	w.skip = true
	// Three loops at least: the first is the baseline.
	if at >= w.length && len(w.samples) >= 3 {
		w.done = true
		c.app.RequestQuit()
	}
	return nil
}

// processPSS reads the proportional set size from the kernel.
func processPSS() (int64, error) {
	data, err := os.ReadFile("/proc/self/smaps_rollup")
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) == 3 && f[0] == "Pss:" {
			kb, err := strconv.ParseInt(f[1], 10, 64)
			return kb * 1024, err
		}
	}
	return 0, errors.New("smaps_rollup has no Pss line")
}

func (w *windowSoak) frame(f perf.FrameStats) {
	if w.begin.IsZero() || w.done {
		return
	}
	if w.skip {
		w.skip = false
		return
	}
	q := int(4 * time.Since(w.begin) / w.length)
	w.quarters[min(q, 3)].add(int64(f.Period), soakPeriod)
	if f.UISamples > 0 {
		w.ui.add(int64(f.UIBytes), soakBytes)
	}
	// Half of the wait is for the renderer to settle.
	if !w.playing && w.settle > 0 && w.client.window.Stats().Images+soakSettle/2 > w.settle {
		w.still.frames++
		w.still.allocs += f.Allocs - min(f.Allocs, f.UIAllocs)
		w.still.bytes += f.AllocBytes - min(f.AllocBytes, f.UIBytes)
	}
	w.allocs += f.Allocs
	w.bytes += f.AllocBytes
	w.n++
}

// failures compares every later sample with the first one.
func (w *windowSoak) failures() []string {
	var bad []string
	if len(w.samples) < 3 {
		return []string{fmt.Sprintf("only %d loops finished", len(w.samples))}
	}
	first := w.samples[0].Flat
	for name, want := range first {
		worst := want
		for _, s := range w.samples[1:] {
			if v := s.Flat[name]; abs(v-want) > abs(worst-want) {
				worst = v
			}
		}
		if float64(abs(worst-want)) > soakTolerance*float64(want) {
			bad = append(bad, fmt.Sprintf("%s moved from %d to %d", name, want, worst))
		}
	}
	end := w.samples[len(w.samples)-1]
	if need := int(soakFullCycles * end.At / soakFull); w.cycles < need {
		bad = append(bad, fmt.Sprintf("%d room cycles in %v, want %d", w.cycles, end.At, need))
	}
	if a, b := w.quarters[0].quantile(990, soakPeriod), w.quarters[3].quantile(990, soakPeriod); w.length >= soakFull && float64(b) > soakPacing*float64(a) {
		bad = append(bad, fmt.Sprintf("frame p99 rose from %v to %v", time.Duration(a), time.Duration(b)))
	}
	if w.ui.n > 0 {
		if n := w.ui.quantile(500, soakBytes); n > capUIIdleBytes {
			bad = append(bad, fmt.Sprintf("the UI allocates %d bytes in the median frame, cap %d", n, capUIIdleBytes))
		}
		if n := w.ui.quantile(990, soakBytes); n > capUIRedrawBytes {
			bad = append(bad, fmt.Sprintf("the UI allocates %d bytes in a redraw, cap %d", n, capUIRedrawBytes))
		}
	}
	if n := w.still.frames; n > 0 && (w.still.allocs/n > capGPUAllocs || w.still.bytes/n > capGPUBytes) {
		bad = append(bad, fmt.Sprintf("the GPU layer makes %d allocations, %d bytes a frame, cap %d, %d", w.still.allocs/n, w.still.bytes/n, capGPUAllocs, capGPUBytes))
	}
	slices.Sort(bad)
	return bad
}

func abs(v int64) int64 { return max(v, -v) }

func (w *windowSoak) report() error {
	bad := w.failures()
	audio := traversalAudio(w.client.output)
	if n, measured := audio["underruns"]; n != 0 {
		bad = append(bad, fmt.Sprintf("%d audio underruns", n))
	} else if !measured && w.length >= soakFull {
		bad = append(bad, "audio underruns not measured")
	}
	if n, stacks, err := soak.LeakedGoroutines(); err != nil || n != 0 {
		bad = append(bad, fmt.Sprintf("%d leaked goroutines (%v):\n%s", n, err, stacks))
	}
	p99 := make([]int64, len(w.quarters))
	frames := 0
	for i := range w.quarters {
		p99[i] = w.quarters[i].quantile(990, soakPeriod)
		frames += w.quarters[i].n
	}
	gc := gcHistogram()
	pauses, p99GC := pauseQuantile(gc.Buckets, gc.Counts, w.startGC, .99)
	err := json.NewEncoder(os.Stdout).Encode(map[string]any{
		"test": "refgame.soak.window", "length_ns": w.length, "speed": w.speed, "loops": len(w.samples),
		"room_cycles": w.cycles, "samples": w.samples, "frames": frames, "period_p99_quarters_ns": p99,
		"gc_pauses": pauses, "gc_pause_p99_upper_ns": int64(p99GC * 1e9),
		"allocs_per_frame": w.allocs / max(w.n, 1), "alloc_bytes_per_frame": w.bytes / max(w.n, 1),
		"gpu_layer_frames": w.still.frames, "gpu_layer_allocs": w.still.allocs / max(w.still.frames, 1), "gpu_layer_bytes": w.still.bytes / max(w.still.frames, 1),
		"ui_frames": w.ui.n, "ui_bytes_median": w.ui.quantile(500, soakBytes), "ui_bytes_p99": w.ui.quantile(990, soakBytes), "ui_bytes_max": w.ui.quantile(1000, soakBytes),
		"audio": audio, "failures": bad,
		// Text is drawn into panel images on the CPU, so the game has no
		// glyph atlas; the images are in the "other" and "texture" tags.
		"not_applicable": []string{"glyph atlas pages"},
	})
	if len(bad) > 0 {
		return errors.Join(err, errors.New("soak: "+strings.Join(bad, "; ")))
	}
	return err
}

// pauseQuantile returns the number of pauses since start and the upper
// edge of the bucket that holds quantile q, in seconds.
func pauseQuantile(buckets []float64, counts, start []uint64, q float64) (uint64, float64) {
	var total, seen uint64
	for i, c := range counts {
		total += c - start[i]
	}
	for i, c := range counts {
		if seen += c - start[i]; total > 0 && float64(seen) >= q*float64(total) {
			return total, buckets[i+1]
		}
	}
	return total, 0
}
