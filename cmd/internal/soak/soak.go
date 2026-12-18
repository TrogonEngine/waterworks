// Package soak loops a scenario in one world for many seeds and checks
// that nothing drifts or leaks (refgame.soak, §13 M7.1).
package soak

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"runtime/pprof"
	"sync"
	"time"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// HeapTolerance is how far the live heap may move after the first loop.
const HeapTolerance = .02

// Options size a soak.
type Options struct {
	// Seeds are the worlds to run, each twice.
	Seeds []uint64
	// Loops is the least number of times each world plays the scenario.
	// The first loop is the baseline, so at least 2 are needed.
	Loops int
	// MinTicks adds loops until a world has run this many ticks.
	MinTicks uint64
	// Report receives each finished seed. It may be nil.
	Report func(Seed)
	// step wraps the pilot's step, so a test can plant a fault.
	step  func(*session.Session, func(session.Frame) error) func(session.Frame) error
	ticks *Histogram
}

// Seed is the result of one seed's two worlds.
type Seed struct {
	Seed  uint64 `json:"seed"`
	Loops int    `json:"loops"`
	Ticks uint64 `json:"ticks"` // of each world
	// Chain folds the state hash after every tick of one loop. Every loop
	// of both worlds must give the same value.
	Chain string `json:"chain"`
	Hash  string `json:"hash"` // the state hash at the end of a loop
	// RoomCycles counts the rooms streamed in and released again.
	RoomCycles int `json:"room_cycles"`
	// Heap is the live heap after each loop of the first world.
	Heap []uint64 `json:"heap_bytes"`
	// HeapDrift is the largest change from the first loop, as a fraction.
	HeapDrift float64 `json:"heap_drift"`
	Seconds   float64 `json:"seconds"`
}

// Result is a whole soak.
type Result struct {
	Seeds []Seed `json:"seeds,omitempty"`
	Ticks uint64 `json:"ticks"`
	// HeapDrift compares the live heap with every world closed, after the
	// last seed and after the first.
	HeapDrift  float64 `json:"closed_heap_drift"`
	Goroutines int     `json:"goroutines_over_baseline"`
	Leaked     int     `json:"leaked_goroutines"`
	// The time of a simulation tick, and the collector's pauses.
	TickMedian time.Duration `json:"tick_median_ns"`
	TickP99    time.Duration `json:"tick_p99_ns"`
	TickMax    time.Duration `json:"tick_max_ns"`
	Pauses     uint64        `json:"gc_pauses"`
	PauseP99   time.Duration `json:"gc_pause_p99_upper_ns"`
	Procs      int           `json:"gomaxprocs"`
}

// Seeds returns the first n seeds of a soak, the scenario's own 42 first.
func Seeds(n int) []uint64 {
	seeds := make([]uint64, n)
	for i := range seeds {
		seeds[i] = 42 + uint64(i)
	}
	return seeds
}

// LiveHeap collects twice, which also empties the sync.Pools, and returns
// the bytes of live objects.
func LiveHeap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// reserveGoroutines leaves dead goroutines on the runtime's free lists.
// The runtime keeps their descriptors for reuse in a list per processor
// and never frees them, so without this every few worlds of script
// coroutines add some to the heap, which then looks like a slow leak.
func reserveGoroutines() {
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 96 * runtime.GOMAXPROCS(0) {
		wg.Go(func() { <-stop })
	}
	close(stop)
	wg.Wait()
}

// LeakedGoroutines returns the number of goroutines blocked on something
// nothing can reach any more, with their stacks.
func LeakedGoroutines() (int, string, error) {
	p := pprof.Lookup("goroutineleak")
	if p == nil {
		return 0, "", errors.New("soak: this Go runtime has no goroutine leak profile")
	}
	// Writing the profile runs the collection that finds them.
	var b bytes.Buffer
	if err := p.WriteTo(&b, 1); err != nil {
		return 0, "", err
	}
	return p.Count(), b.String(), nil
}

// Drift is the largest change of the later samples from the first.
func Drift(samples []uint64) float64 {
	var worst float64
	for _, v := range samples {
		if d := math.Abs(float64(v)-float64(samples[0])) / float64(samples[0]); d > worst {
			worst = d
		}
	}
	return worst
}

// Run plays the scenario for every seed and returns what it measured. The
// error joins every check that failed.
func Run(ctx context.Context, sc autopilot.Scenario, o Options) (Result, error) {
	if len(o.Seeds) == 0 || o.Loops < 2 {
		return Result{}, errors.New("soak: needs a seed and at least 2 loops")
	}
	var res Result
	var errs []error
	base := runtime.NumGoroutine()
	reserveGoroutines()
	closed := make([]uint64, 0, len(o.Seeds))
	o.ticks = &Histogram{Width: int64(2 * time.Microsecond)}
	collector := StartPauses()
	for _, seed := range o.Seeds {
		begin := time.Now()
		first, err := world(ctx, sc, seed, o)
		if err != nil {
			return res, fmt.Errorf("seed %d: %w", seed, err)
		}
		second, err := world(ctx, sc, seed, o)
		if err != nil {
			return res, fmt.Errorf("seed %d, second world: %w", seed, err)
		}
		if first.Chain != second.Chain || first.Ticks != second.Ticks {
			errs = append(errs, fmt.Errorf("seed %d: worlds disagree: %s after %d ticks, %s after %d", seed, first.Chain, first.Ticks, second.Chain, second.Ticks))
		}
		for i, s := range []Seed{first, second} {
			if s.HeapDrift > HeapTolerance {
				errs = append(errs, fmt.Errorf("seed %d, world %d: live heap moved %.2f%% after the first loop: %d", seed, i+1, s.HeapDrift*100, s.Heap))
			}
		}
		first.Seconds = time.Since(begin).Seconds()
		res.Seeds = append(res.Seeds, first)
		res.Ticks += first.Ticks + second.Ticks
		closed = append(closed, LiveHeap())
		if o.Report != nil {
			o.Report(first)
		}
	}
	res.HeapDrift = Drift(closed)
	if res.HeapDrift > HeapTolerance {
		errs = append(errs, fmt.Errorf("live heap with every world closed moved %.2f%%: %d", res.HeapDrift*100, closed))
	}
	res.Procs = runtime.GOMAXPROCS(0)
	res.TickMedian, res.TickP99, res.TickMax = time.Duration(o.ticks.Quantile(500)), time.Duration(o.ticks.Quantile(990)), time.Duration(o.ticks.Quantile(1000))
	res.Pauses, res.PauseP99 = collector.Since()
	// A goroutine that was told to stop may still be returning.
	for range 100 {
		if res.Goroutines = runtime.NumGoroutine() - base; res.Goroutines <= 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if res.Goroutines > 0 {
		errs = append(errs, fmt.Errorf("%d goroutines more than before the soak", res.Goroutines))
	}
	n, stacks, err := LeakedGoroutines()
	res.Leaked = n
	if err != nil {
		errs = append(errs, err)
	} else if n != 0 {
		errs = append(errs, fmt.Errorf("%d leaked goroutines:\n%s", n, stacks))
	}
	return res, errors.Join(errs...)
}

// world loops the scenario in one streaming session, rewinding to the
// start after each loop.
func world(ctx context.Context, sc autopilot.Scenario, seed uint64, o Options) (r Seed, err error) {
	s, err := session.NewStreaming(seed, settings.Defaults("en"))
	if err != nil {
		return r, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	start, err := s.Checkpoint()
	if err != nil {
		return r, err
	}
	r.Seed = seed
	chain := uint64(0)
	resident := s.SluiceActive()
	step := func(f session.Frame) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		begin := time.Now()
		if err := s.Step(f); err != nil {
			return err
		}
		o.ticks.Add(int64(time.Since(begin)))
		chain = (chain^s.Hash())*0x100000001b3 + 1
		if now := s.SluiceActive(); now != resident {
			if resident = now; !now {
				r.RoomCycles++
			}
		}
		return nil
	}
	if o.step != nil {
		step = o.step(s, step)
	}
	pilot := autopilot.Offline(s, step)
	for r.Loops < o.Loops || r.Ticks < o.MinTicks {
		if r.Loops > 0 {
			if err := s.Restore(start); err != nil {
				return r, err
			}
			resident = s.SluiceActive()
		}
		chain = 0
		if err := pilot.Run(sc, false); err != nil {
			return r, fmt.Errorf("loop %d: %w", r.Loops+1, err)
		}
		r.Loops++
		r.Ticks += s.Tick()
		got, hash := fmt.Sprintf("%016x", chain), fmt.Sprintf("%016x", s.Hash())
		if r.Loops == 1 {
			r.Chain, r.Hash = got, hash
		} else if got != r.Chain || hash != r.Hash {
			return r, fmt.Errorf("loop %d ended at %s/%s, loop 1 at %s/%s", r.Loops, got, hash, r.Chain, r.Hash)
		}
		r.Heap = append(r.Heap, LiveHeap())
	}
	r.HeapDrift = Drift(r.Heap)
	return r, nil
}
