package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/headless/child"
)

// runawaySources are two runaway agent builds, as one module with no
// dependencies so they build outside the workspace. Each stops itself
// short of harm if the limiter ever fails to kill it.
var runawaySources = map[string]string{
	"go.mod": "module runaway\n\ngo 1.27\n",
	"spin/main.go": `package main

import "time"

func main() {
	stop := time.Now().Add(30 * time.Second)
	x := uint64(1)
	for i := 0; i&(1<<20-1) != 0 || time.Now().Before(stop); i++ {
		x = x*6364136223846793005 + 1442695040888963407
	}
	println(x)
}
`,
	"hog/main.go": `package main

func main() {
	var keep [][]byte
	for len(keep) < 2048 {
		b := make([]byte, 1<<20)
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		keep = append(keep, b)
	}
}
`,
}

// TestRunawayBuildKilled is the M5.5 gate with the editor's real frame: a
// runaway agent build runs as a child under limits and is killed at its CPU
// and memory limits, while the editor repaints its whole 1440x900 overlay
// (the read model and the CPU paint; no GPU here) at 60 Hz with its p99
// frame time held. The engine's own TestRunawayBuildKilled
// (trogon/headless/child) covers the wall-clock limit, cancel and the
// process-group kill.
func TestRunawayBuildKilled(t *testing.T) {
	e, _ := newTestEditor(t)
	src := t.TempDir()
	for name, text := range runawaySources {
		path := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Compile both before measuring, so the frames see only the runaways.
	for _, name := range []string{"spin", "hog"} {
		r, err := child.Build(t.Context(), child.BuildSpec{Package: "./" + name, Dir: src, Output: filepath.Join(src, name+".bin"),
			Env: []string{"GOWORK=off", "GOFLAGS=-mod=mod"}}, child.BuildLimits)
		if err != nil || !r.OK() {
			t.Fatalf("build %s: %v %s\n%s", name, err, r, r.Stderr)
		}
	}
	q := child.NewQueue()

	frame := func() {
		e.layer = nil // a full repaint: the packet and the whole overlay
		e.paintOverlay(1440, 900)
	}
	for range 30 { // warm the painter's caches, as a running editor has
		frame()
	}
	// With fewer than 100 frames nearest-rank p99 is just the maximum.
	// Alternate idle and loaded windows, keeping every frame and checking
	// both process limits on every trial, independently of frame timing.
	const trials = 3
	var base, load []time.Duration
	const mem = 256 << 20
	var results []child.Result
	var errs []error
	run := func() {
		for _, c := range []struct {
			bin  string
			l    child.Limits
			want child.Reason
		}{
			{"spin", child.Limits{CPU: time.Second, Wall: 20 * time.Second, Nice: 10}, child.KilledCPU},
			{"hog", child.Limits{Memory: mem, CPU: 20 * time.Second, Wall: 20 * time.Second, Nice: 10}, child.KilledMemory},
		} {
			rep, err := q.Do(t.Context(), child.Job{Binary: filepath.Join(src, c.bin+".bin"), Limits: c.l})
			if err != nil {
				errs = append(errs, err)
				continue
			}
			r := *rep.Run
			results = append(results, r)
			if r.Reason != c.want {
				errs = append(errs, fmt.Errorf("%s: %s, want %s\n%s", c.bin, r, c.want, r.Stderr))
			}
		}
	}
	for range trials {
		base = append(base, editorFrames(frame, func() { time.Sleep(time.Second) })...)
		load = append(load, editorFrames(frame, run)...)
	}
	for _, err := range errs {
		t.Error(err)
	}
	if len(results) != 2*trials {
		t.Fatalf("only %d of %d child results", len(results), 2*trials)
	}
	for i := range trials {
		if cpu := results[2*i].CPU; cpu < 950*time.Millisecond || cpu > 1300*time.Millisecond {
			t.Errorf("trial %d spin killed after %s of CPU, want about 1 s", i+1, cpu)
		}
		if rss := results[2*i+1].PeakRSS; rss < mem || rss > mem+mem/2 {
			t.Errorf("trial %d hog killed at %d MiB resident, want %d to %d MiB", i+1, rss>>20, mem>>20, (mem+mem/2)>>20)
		}
	}
	if len(base) < 100 || len(load) < 100 {
		t.Fatalf("insufficient frames for p99: baseline %d, loaded %d", len(base), len(load))
	}
	bp, lp := framePercentile(base, 99), framePercentile(load, 99)
	budget := 2*bp + 4*time.Millisecond
	t.Logf("editor frame p99: baseline %s over %d frames, with runaway builds %s over %d frames (budget %s); %v",
		bp, len(base), lp, len(load), budget, results)
	if lp > budget {
		t.Errorf("editor frame p99 %s with runaway builds exceeds %s (2 x baseline %s + 4 ms)", lp, budget, bp)
	}
}

// editorFrames runs frame at 60 Hz on one goroutine while during runs, and
// returns each frame's time from its tick to the end of its work.
func editorFrames(frame, during func()) []time.Duration {
	stop, done := make(chan struct{}), make(chan []time.Duration)
	go func() {
		var times []time.Duration
		tick := time.NewTicker(time.Second / 60)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				done <- times
				return
			case at := <-tick.C:
				frame()
				times = append(times, time.Since(at))
			}
		}
	}()
	during()
	close(stop)
	return <-done
}

// framePercentile is the nearest-rank p-th percentile.
func framePercentile(d []time.Duration, p int) time.Duration {
	if len(d) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(d))
	return s[(len(s)*p+99)/100-1]
}
