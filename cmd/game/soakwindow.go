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

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/perf"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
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
	// Lavapipe keeps 64 KiB blocks for the frames it draws, and for minutes
	// at a time it keeps a tenth of the process's memory more. Traced over
	// 68 loops, that came back every time. Only a long run outlasts it.
	soakPSS      = .05
	soakPSSLoops = 40
	soakPSSShort = .15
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

// soakSample holds what must stay flat, by name, after one loop.
type soakSample struct {
	At     time.Duration    `json:"at_ns"`
	Cycles int              `json:"room_cycles"`
	Load   string           `json:"load"` // of the machine, to judge timings by
	PSS    int64            `json:"pss"`
	Own    int64            `json:"pss_own"`  // without what files back
	Go     int64            `json:"go_bytes"` // the Go runtime's part of it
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
	ready    bool   // to start the next loop
	images   uint64 // presented so far
	settle   uint64 // sample once this many were
	begin    time.Time
	resident roomview.Parts
	cycles   int
	samples  []soakSample
	quarters [4]soak.Histogram
	ticks    soak.Histogram                         // the simulation's time
	ui       soak.Histogram                         // bytes a frame, with -measure-ui
	still    struct{ frames, allocs, bytes uint64 } // standing, without the UI
	skip     bool                                   // the next frame holds the sample's own work
	allocs   uint64
	bytes    uint64
	n        uint64
	pauses   soak.Pauses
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
	w.ui.Width, w.ticks.Width = 64, int64(2*time.Microsecond)
	w.ready = true // the route places the Keeper before the first tick
	for i := range w.quarters {
		w.quarters[i].Width = int64(20 * time.Microsecond) // up to 1 s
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
			w.pauses = soak.StartPauses()
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				app.Input().Push(core.InputEvent{Source: core.SourceAgent, Kind: kind, Code: platform.KeyEnter})
			}
		}
		w.images = c.window.Stats().Images
		now := c.room.Resident()
		w.cycles += bits.OnesCount8(uint8(w.resident &^ now))
		w.resident = now
		// The renderer gives memory back some frames after the last use.
		if w.playing || w.ready || w.done || c.menu.Screen() != menu.Play || w.images < w.settle {
			return
		}
		if w.restored {
			if err := w.sample(); err != nil {
				c.fail(err)
			}
		}
		w.ready = !w.done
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
		begin := time.Now()
		err = s.Step(next)
		w.ticks.Add(int64(time.Since(begin)))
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
		if !w.ready {
			return session.Frame{}, nil
		}
		w.ready = false
		if w.restored {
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
		w.settle = w.images + soakSettle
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
	pss, own, err := processPSS()
	if err != nil {
		return err
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	at := time.Since(w.begin)
	load, _ := os.ReadFile("/proc/loadavg")
	w.samples = append(w.samples, soakSample{At: at, Cycles: w.cycles, PSS: pss, Own: own, Go: int64(m.Sys - m.HeapReleased), Load: strings.TrimSpace(string(load)), Flat: flat})
	fmt.Fprintf(os.Stderr, "soak loop %d at %v: %d room cycles, heap %d, pss %d (own %d, go %d), vram %d\n", len(w.samples), at.Round(time.Second), w.cycles, flat["heap"], pss, own, m.Sys-m.HeapReleased, r.Memory.Total)
	w.skip = true
	// Three loops at least: the first is the baseline.
	if at >= w.length && len(w.samples) >= 3 {
		w.done = true
		c.app.RequestQuit()
	}
	return nil
}

// processPSS reads the proportional set size from the kernel, and the part
// of it that no file backs. Only that part can leak, and the rest moves
// when another process maps the same libraries: the kernel splits their
// pages between the two.
func processPSS() (all, own int64, err error) {
	data, err := os.ReadFile("/proc/self/smaps_rollup")
	if err != nil {
		return 0, 0, err
	}
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) != 3 || !strings.HasPrefix(f[0], "Pss") {
			continue
		}
		kb, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			return 0, 0, err
		}
		switch f[0] {
		case "Pss:":
			all = kb * 1024
		case "Pss_Anon:", "Pss_Shmem:":
			own += kb * 1024
		}
	}
	if all == 0 || own == 0 {
		return 0, 0, errors.New("smaps_rollup lacks the Pss lines")
	}
	return all, own, nil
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
	w.quarters[min(q, 3)].Add(int64(f.Period))
	if f.UISamples > 0 {
		w.ui.Add(int64(f.UIBytes))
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
			v := s.Flat[name]
			if name == "heap" {
				// A busy machine can catch a buffer between two uses. Only
				// a rise is a leak.
				v = max(v, want)
			}
			if abs(v-want) > abs(worst-want) {
				worst = v
			}
		}
		if float64(abs(worst-want)) > soakTolerance*float64(want) {
			bad = append(bad, fmt.Sprintf("%s moved from %d to %d", name, want, worst))
		}
	}
	quarter, limit := max(1, len(w.samples)/4), soakPSS
	if len(w.samples) < soakPSSLoops {
		limit = soakPSSShort
	}
	if a, b := medianPSS(w.samples[:quarter]), medianPSS(w.samples[len(w.samples)-quarter:]); float64(b) > (1+limit)*float64(a) {
		bad = append(bad, fmt.Sprintf("the process's own memory rose from %d to %d", a, b))
	}
	end := w.samples[len(w.samples)-1]
	if need := int(soakFullCycles * end.At / soakFull); w.cycles < need {
		bad = append(bad, fmt.Sprintf("%d room cycles in %v, want %d", w.cycles, end.At, need))
	}
	if a, b := w.quarters[0].Quantile(990), w.quarters[3].Quantile(990); w.length >= soakFull && float64(b) > soakPacing*float64(a) {
		bad = append(bad, fmt.Sprintf("frame p99 rose from %v to %v", time.Duration(a), time.Duration(b)))
	}
	if w.ui.N > 0 {
		if n := w.ui.Quantile(500); n > capUIIdleBytes {
			bad = append(bad, fmt.Sprintf("the UI allocates %d bytes in the median frame, cap %d", n, capUIIdleBytes))
		}
		if n := w.ui.Quantile(990); n > capUIRedrawBytes {
			bad = append(bad, fmt.Sprintf("the UI allocates %d bytes in a redraw, cap %d", n, capUIRedrawBytes))
		}
	}
	if n := w.still.frames; n > 0 && (w.still.allocs/n > capGPUAllocs || w.still.bytes/n > capGPUBytes) {
		bad = append(bad, fmt.Sprintf("the GPU layer makes %d allocations, %d bytes a frame, cap %d, %d", w.still.allocs/n, w.still.bytes/n, capGPUAllocs, capGPUBytes))
	}
	slices.Sort(bad)
	return bad
}

func medianPSS(samples []soakSample) int64 {
	var own []int64
	for _, s := range samples {
		own = append(own, s.Own)
	}
	slices.Sort(own)
	return own[len(own)/2]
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
		p99[i] = w.quarters[i].Quantile(990)
		frames += w.quarters[i].N
	}
	pauses, pause := w.pauses.Since()
	err := json.NewEncoder(os.Stdout).Encode(map[string]any{
		"test": "refgame.soak.window", "length_ns": w.length, "speed": w.speed, "loops": len(w.samples),
		"room_cycles": w.cycles, "samples": w.samples, "frames": frames, "period_p99_quarters_ns": p99,
		"tick_p99_ns": w.ticks.Quantile(990), "tick_max_ns": w.ticks.Quantile(1000), "gomaxprocs": runtime.GOMAXPROCS(0), "cpus": runtime.NumCPU(),
		"gc_pauses": pauses, "gc_pause_p99_upper_ns": pause,
		"allocs_per_frame": w.allocs / max(w.n, 1), "alloc_bytes_per_frame": w.bytes / max(w.n, 1),
		"gpu_layer_frames": w.still.frames, "gpu_layer_allocs": w.still.allocs / max(w.still.frames, 1), "gpu_layer_bytes": w.still.bytes / max(w.still.frames, 1),
		"ui_frames": w.ui.N, "ui_bytes_median": w.ui.Quantile(500), "ui_bytes_p99": w.ui.Quantile(990), "ui_bytes_max": w.ui.Quantile(1000),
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
