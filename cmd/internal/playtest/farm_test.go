package playtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/waterworks/game/rooms"
)

// TestFarmWorkerProcess is not a test: the farm tests run the test binary
// again as their worker process, and it serves jobs here. Its hooks
// (environment variables) make a worker exit or panic on a seed, run
// slowly or fail to load the level.
func TestFarmWorkerProcess(t *testing.T) {
	if os.Getenv("FARM_WORKER_TEST") == "" {
		t.Skip("the farm tests' worker process")
	}
	level := rooms.Sources
	if os.Getenv("FARM_LEVEL_FAIL") != "" {
		level = func() (*rooms.Bundle, error) { return nil, errors.New("no rooms") }
	}
	hook := func(name string) (uint64, bool) {
		v, err := strconv.ParseUint(os.Getenv(name), 10, 64)
		return v, err == nil
	}
	h := NewHost("", level)
	run := func(ctx context.Context, name string, data []byte, seed uint64) (Case, error) {
		if s, ok := hook("FARM_EXIT_SEED"); ok && s == seed {
			os.Exit(3)
		}
		if s, ok := hook("FARM_PANIC_SEED"); ok && s == seed {
			panic(fmt.Sprintf("seed %d", seed))
		}
		if ms, ok := hook("FARM_SLOW_MS"); ok {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		return h.RunSeed(ctx, name, data, seed)
	}
	if err := serveWorker(context.Background(), os.Stdin, os.Stdout, h.loadLevel, run); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// testFarm runs this test binary as the workers, with env set for them.
func testFarm(env ...string) Farm {
	return Farm{Command: []string{os.Args[0], "-test.run=^TestFarmWorkerProcess$"}, Env: append([]string{"FARM_WORKER_TEST=1"}, env...)}
}

func readSlice(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory("../../.."), "slice.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestFarmMatchesHost: each seed's case from worker processes is the case
// RunSeed reports in this process, in the order of the seeds, duplicates
// included; the scenario's own seed gives Host.Run's case.
func TestFarmMatchesHost(t *testing.T) {
	data := readSlice(t)
	seeds := []uint64{1, 42, 7, 1 << 40, 42, 3}
	f := testFarm()
	f.Workers = 3
	rep, err := f.Run(t.Context(), "slice", data, seeds, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Workers != 3 || rep.Trials != len(seeds) || rep.Truncated || rep.Restarts != 0 || len(rep.Results) != len(seeds) || rep.Elapsed <= 0 {
		t.Fatalf("report %+v", rep)
	}
	level := testLevel(t)
	h := NewHost("", func() (*rooms.Bundle, error) { return level, nil })
	hashes := map[string]bool{}
	for i, r := range rep.Results {
		want, err := h.RunSeed(t.Context(), "slice", data, seeds[i])
		if err != nil {
			t.Fatal(err)
		}
		if r.Seed != seeds[i] || r.Crashed || r.Case != want || want.Seed != seeds[i] || want.Failure != "" {
			t.Errorf("seed %d: farm %+v, host %+v", seeds[i], r, want)
		}
		hashes[r.Case.Hash] = true
	}
	own, _, err := h.Run(t.Context(), "slice", data, false)
	if err != nil || own != rep.Results[1].Case {
		t.Errorf("seed 42: host %+v %v, farm %+v", own, err, rep.Results[1].Case)
	}
	t.Logf("%d seeds, %d distinct final hashes, %v", len(seeds), len(hashes), rep.Elapsed)

	// Asking for fewer workers than the farm allows.
	rep, err = f.Run(t.Context(), "slice", data, seeds[:2], 1)
	if err != nil || rep.Workers != 1 || len(rep.Results) != 2 {
		t.Fatalf("one worker: %+v %v", rep, err)
	}
}

// TestFarmCrashIsolated: a worker that exits, or panics, fails only the
// seed it was running; the farm starts another worker for the rest.
func TestFarmCrashIsolated(t *testing.T) {
	data := readSlice(t)
	f := testFarm("FARM_EXIT_SEED=3", "FARM_PANIC_SEED=6")
	f.Workers = 2
	seeds := []uint64{1, 2, 3, 4, 5, 6, 7, 8}
	rep, err := f.Run(t.Context(), "slice", data, seeds, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Results) != len(seeds) || rep.Restarts < 1 || rep.Restarts > 2 || rep.Truncated {
		t.Fatalf("report %+v", rep)
	}
	for i, r := range rep.Results {
		switch r.Seed {
		case 3:
			if !r.Crashed || r.Case.Seed != 3 || r.Case.Name != "slice" || !strings.Contains(r.Case.Failure, "exit status 3") {
				t.Errorf("exit: %+v", r)
			}
		case 6:
			if !r.Crashed || !strings.Contains(r.Case.Failure, "exit status 2; panic: seed 6") {
				t.Errorf("panic: %+v", r)
			}
		default:
			if r.Crashed || r.Case.Failure != "" || r.Seed != seeds[i] {
				t.Errorf("seed %d: %+v", seeds[i], r)
			}
		}
	}
	t.Logf("crash: %s", rep.Results[2].Case.Failure)
	t.Logf("panic: %s", rep.Results[5].Case.Failure)
}

func TestFarmLimits(t *testing.T) {
	data := readSlice(t)
	ctx := t.Context()
	f := testFarm()
	f.MaxSeeds = 4
	if _, err := f.Run(ctx, "slice", data, make([]uint64, 5), 0); !errors.Is(err, ErrTooManySeeds) {
		t.Fatalf("5 seeds of 4: %v", err)
	}
	if _, err := (Farm{}).Run(ctx, "slice", data, make([]uint64, DefaultMaxSeeds+1), 0); !errors.Is(err, ErrTooManySeeds) {
		t.Fatalf("past the default cap: %v", err)
	}
	for name, run := range map[string]func() error{
		"no command":       func() error { _, err := (Farm{}).Run(ctx, "slice", data, []uint64{1}, 0); return err },
		"no seeds":         func() error { _, err := f.Run(ctx, "slice", data, nil, 0); return err },
		"no name":          func() error { _, err := f.Run(ctx, "", data, []uint64{1}, 0); return err },
		"no data":          func() error { _, err := f.Run(ctx, "slice", nil, []uint64{1}, 0); return err },
		"negative workers": func() error { _, err := f.Run(ctx, "slice", data, []uint64{1}, -1); return err },
	} {
		if err := run(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.Run(cancelled, "slice", data, []uint64{1}, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	// An invalid name is refused by the worker, which fails the run.
	if _, err := f.Run(ctx, "a/b", data, []uint64{1, 2}, 0); err == nil || !strings.Contains(err.Error(), "invalid scenario name") {
		t.Fatalf("invalid name: %v", err)
	}
	// An invalid scenario is each seed's failure, as for Host.Run.
	rep, err := f.Run(ctx, "bad", []byte("{"), []uint64{1, 2}, 0)
	if err != nil || len(rep.Results) != 2 || rep.Results[1].Case.Failure != "invalid scenario file" || rep.Results[1].Crashed {
		t.Fatalf("invalid scenario: %+v %v", rep, err)
	}
	// Workers that cannot load the level, or cannot run at all.
	if _, err := testFarm("FARM_LEVEL_FAIL=1").Run(ctx, "slice", data, []uint64{1, 2}, 0); err == nil || !strings.Contains(err.Error(), "did not start: no rooms") {
		t.Fatalf("level: %v", err)
	}
	if _, err := (Farm{Command: []string{filepath.Join(t.TempDir(), "missing")}}).Run(ctx, "slice", data, []uint64{1}, 0); err == nil {
		t.Fatal("a missing worker binary ran")
	}
	if _, err := (Farm{Command: []string{"true"}}).Run(ctx, "slice", data, []uint64{1}, 0); err == nil || !strings.Contains(err.Error(), "did not start: exit status 0") {
		t.Fatalf("a worker that exits at once: %v", err)
	}
}

// TestFarmDeadline: past its timeout the farm stops its workers and
// reports the seeds that finished; a cancelled run is an error.
func TestFarmDeadline(t *testing.T) {
	// Each job takes the worker's 300 ms: an invalid scenario fails at
	// once, even under the race detector.
	data := []byte("{")
	seeds := make([]uint64, 40)
	for i := range seeds {
		seeds[i] = uint64(i)
	}
	f := testFarm("FARM_SLOW_MS=300")
	f.Workers, f.Timeout = 2, 2*time.Second
	start := time.Now()
	rep, err := f.Run(t.Context(), "bad", data, seeds, 0)
	if err != nil || !rep.Truncated || len(rep.Results) == 0 || len(rep.Results) >= len(seeds) || rep.Trials != len(rep.Results) {
		t.Fatalf("truncated run: %d results, %+v %v", len(rep.Results), rep.Truncated, err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the farm stopped %v after its start", took)
	}
	for i := 1; i < len(rep.Results); i++ {
		if rep.Results[i].Seed <= rep.Results[i-1].Seed {
			t.Fatalf("results out of seed order: %+v", rep.Results)
		}
	}
	t.Logf("%d of %d seeds before the deadline", len(rep.Results), len(seeds))

	// The context's deadline truncates too.
	f.Timeout = 0
	ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
	defer cancel()
	if rep, err := f.Run(ctx, "bad", data, seeds, 0); err != nil || !rep.Truncated {
		t.Fatalf("context deadline: %+v %v", rep.Truncated, err)
	}

	// Cancelled while running.
	ctx, cancel = context.WithCancel(t.Context())
	time.AfterFunc(time.Second, cancel)
	if _, err := f.Run(ctx, "bad", data, seeds, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run: %v", err)
	}
}

// TestServeWorker drives the worker loop in this process.
func TestServeWorker(t *testing.T) {
	data := readSlice(t)
	level := testLevel(t)
	var in bytes.Buffer
	enc := json.NewEncoder(&in)
	for _, j := range []farmJob{{Name: "slice", Data: data, Seed: 5}, {Seed: 6}, {Name: "x/y", Data: data, Seed: 1}} {
		if err := enc.Encode(j); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := ServeWorker(t.Context(), func() (*rooms.Bundle, error) { return level, nil }, &in, &out); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	var replies []farmReply
	for {
		var r farmReply
		if err := dec.Decode(&r); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		replies = append(replies, r)
	}
	h := NewHost("", func() (*rooms.Bundle, error) { return level, nil })
	if len(replies) != 4 || !replies[0].Ready || replies[1].Case == nil || replies[2].Case == nil || replies[3].Error == "" {
		t.Fatalf("replies %+v", replies)
	}
	for i, seed := range []uint64{5, 6} {
		if want, err := h.RunSeed(t.Context(), "slice", data, seed); err != nil || *replies[i+1].Case != want {
			t.Errorf("seed %d: %+v, want %+v %v", seed, replies[i+1].Case, want, err)
		}
	}

	// A malformed job line ends the loop with an error, as does a level
	// that does not load (after saying why) or a closed output.
	out.Reset()
	if err := ServeWorker(t.Context(), func() (*rooms.Bundle, error) { return level, nil }, strings.NewReader("{"), &out); err == nil {
		t.Fatal("malformed job accepted")
	}
	out.Reset()
	if err := ServeWorker(t.Context(), func() (*rooms.Bundle, error) { return nil, errors.New("no rooms") }, strings.NewReader(""), &out); err == nil || !strings.Contains(out.String(), "no rooms") {
		t.Fatalf("level error: %v %q", err, out.String())
	}
	if err := ServeWorker(t.Context(), func() (*rooms.Bundle, error) { return level, nil }, strings.NewReader(""), failWriter{}); err == nil {
		t.Fatal("wrote to a closed output")
	}
	in.Reset()
	if err := enc.Encode(farmJob{Name: "slice", Data: data, Seed: 1}); err != nil {
		t.Fatal(err)
	}
	if err := serveWorker(t.Context(), &in, &limitWriter{n: 1}, func() error { return nil }, h.RunSeed); err == nil {
		t.Fatal("reply to a closed output")
	}
	if _, err := NewHost("", func() (*rooms.Bundle, error) { return nil, errors.New("no rooms") }).RunSeed(t.Context(), "slice", data, 1); err == nil {
		t.Fatal("ran without a level")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

// limitWriter accepts n writes.
type limitWriter struct{ n int }

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.n == 0 {
		return 0, errors.New("closed")
	}
	w.n--
	return len(p), nil
}

func TestHeadBufferAndClip(t *testing.T) {
	h := &headBuffer{max: 4}
	for _, s := range []string{"ab", "cdef", "gh"} {
		if n, err := h.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatal(n, err)
		}
	}
	if h.String() != "abcd" {
		t.Fatalf("head %q", h.String())
	}
	if clip("abc", 3) != "abc" || clip("abcdef", 3) != "abc…" || clip("aé", 2) != "a…" {
		t.Fatal("clip")
	}
}

// TestFarmThroughput measures the farm's scaling (M5.5): one worker
// against N (up to the CPU count) on the same seeds of a short scenario.
// Efficiency is (T1 / TN) / N. Set FARM_THROUGHPUT=1 to run it; the
// done-when gate (80% of linear, a proposal) is reported, not enforced.
// FARM_THROUGHPUT_MAX sets the largest worker count (the CPU count by
// default), FARM_THROUGHPUT_PER_WORKER the seeds per worker at that count
// (4), and FARM_THROUGHPUT_ENV adds to the workers' environment.
func TestFarmThroughput(t *testing.T) {
	if os.Getenv("FARM_THROUGHPUT") == "" {
		t.Skip("set FARM_THROUGHPUT=1 to measure the farm's scaling")
	}
	data := readSlice(t)
	cores := runtime.NumCPU()
	counts := []int{1}
	for n := 2; n < cores; n *= 2 {
		counts = append(counts, n)
	}
	counts = append(counts, cores)
	if v, err := strconv.Atoi(os.Getenv("FARM_THROUGHPUT_MAX")); err == nil && v > 0 {
		counts = counts[:0]
		for _, n := range []int{1, 2, 4, 8, 16, 32} {
			if n < v {
				counts = append(counts, n)
			}
		}
		counts = append(counts, v)
	}
	per := 4
	if v, err := strconv.Atoi(os.Getenv("FARM_THROUGHPUT_PER_WORKER")); err == nil && v > 0 {
		per = v
	}
	seeds := make([]uint64, per*counts[len(counts)-1])
	for i := range seeds {
		seeds[i] = uint64(i + 1)
	}
	f := testFarm(strings.Fields(os.Getenv("FARM_THROUGHPUT_ENV"))...)
	f.Workers = cores
	one, err := f.Run(t.Context(), "slice", data, seeds[:1], 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("one worker, one seed (process start, level load, one run): %v", one.Elapsed)
	// The same seeds on n goroutines of this process: what the machine
	// gives n simultaneous simulations, without processes or pipes.
	level := testLevel(t)
	h := NewHost("", func() (*rooms.Bundle, error) { return level, nil })
	inProcess := func(n int) time.Duration {
		start := time.Now()
		var next atomic.Int64
		var wg sync.WaitGroup
		for range n {
			wg.Go(func() {
				for i := int(next.Add(1) - 1); i < len(seeds); i = int(next.Add(1) - 1) {
					if c, err := h.RunSeed(t.Context(), "slice", data, seeds[i]); err != nil || c.Failure != "" {
						t.Errorf("seed %d: %+v %v", seeds[i], c, err)
					}
				}
			})
		}
		wg.Wait()
		return time.Since(start)
	}
	var t1, g1 time.Duration
	for _, n := range counts {
		gn := inProcess(n)
		if n == 1 {
			g1 = gn
		}
		rep, err := f.Run(t.Context(), "slice", data, seeds, n)
		if err != nil || len(rep.Results) != len(seeds) || rep.Workers != n {
			t.Fatalf("%d workers: %+v %v", n, rep.Workers, err)
		}
		for _, r := range rep.Results {
			if r.Case.Failure != "" {
				t.Fatalf("seed %d: %s", r.Seed, r.Case.Failure)
			}
		}
		if n == 1 {
			t1 = rep.Elapsed
		}
		eff := float64(t1) / float64(rep.Elapsed) / float64(n)
		t.Logf("cores %d, %d seeds, %2d workers: %6.2fs, %6.2f seeds/s, speed-up %5.2f, efficiency %3.0f%%; %2d goroutines in one process: %6.2fs, speed-up %5.2f",
			cores, len(seeds), n, rep.Elapsed.Seconds(), float64(len(seeds))/rep.Elapsed.Seconds(), float64(t1)/float64(rep.Elapsed), 100*eff,
			n, gn.Seconds(), float64(g1)/float64(gn))
	}
}
