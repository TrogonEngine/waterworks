package playtest

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	runner "github.com/trogonengine/playtest"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
)

type (
	FarmReport = runner.FarmReport
	SeedResult = runner.SeedResult
)

// DefaultMaxSeeds caps the seeds of one farm run (blueprint §15.9).
const DefaultMaxSeeds = 1024

// ErrTooManySeeds is returned for a run past [Farm.MaxSeeds].
var ErrTooManySeeds = errors.New("too many seeds")

// Farm runs one scenario over many seeds in parallel worker processes
// (blueprint §4.7: Stage A runs one headless process per world, which
// also isolates crashes). A worker is the same binary re-executed in a
// worker mode that calls [ServeWorker]: it loads the level once and runs
// one seed per job. A worker that dies fails only the seed it was
// running; the farm starts another for the seeds left.
type Farm struct {
	// Command is the argv of one worker process.
	Command []string
	// Env is added to the workers' environment. Unless GOMAXPROCS is
	// set, each worker gets GOMAXPROCS = CPUs / Workers.
	Env []string
	// Workers is the most worker processes at once; 0 means the CPU count.
	Workers int
	// MaxSeeds caps the seeds of one run; 0 means DefaultMaxSeeds.
	MaxSeeds int
	// Timeout is the wall-clock limit of one run; 0 leaves only the
	// context's deadline. Past either, Run stops the workers and reports
	// the seeds that finished, Truncated.
	Timeout time.Duration
	// Pool, if set, keeps the workers between runs: a later run takes
	// idle workers of the same Command and environment instead of
	// starting processes. Nil starts and ends them with each run.
	Pool *Pool
}

// farmJob is one line to a worker: a seed, and the scenario with the
// first job of each process.
type farmJob struct {
	Name string `json:"name,omitempty"`
	Data []byte `json:"data,omitempty"`
	Seed uint64 `json:"seed"`
}

// farmReply is one line from a worker: Ready once the level is loaded,
// then one Case per job. Error is a job or level the worker refused.
type farmReply struct {
	Ready bool   `json:"ready,omitempty"`
	Case  *Case  `json:"case,omitempty"`
	Error string `json:"error,omitempty"`
}

// Run runs the scenario data, labelled name, once per seed, with the
// scenario's seed replaced: each result is what [Host.RunSeed] reports
// for that seed. workers asks for fewer processes than f.Workers; 0 takes
// f.Workers. The error is for an invalid request, a worker that cannot
// start, or a cancelled ctx; a deadline truncates the report instead.
func (f Farm) Run(ctx context.Context, name string, data []byte, seeds []uint64, workers int) (FarmReport, error) {
	start := time.Now()
	var rep FarmReport
	if limit := cmp.Or(f.MaxSeeds, DefaultMaxSeeds); len(seeds) > limit {
		return rep, fmt.Errorf("%w: %d seeds; the limit is %d", ErrTooManySeeds, len(seeds), limit)
	}
	switch {
	case len(f.Command) == 0:
		return rep, errors.New("missing farm worker command")
	case len(seeds) == 0:
		return rep, errors.New("no seeds")
	case name == "" || len(data) == 0:
		return rep, errors.New("missing scenario")
	case workers < 0:
		return rep, errors.New("negative worker count")
	}
	if err := ctx.Err(); err != nil {
		return rep, err
	}
	n := cmp.Or(f.Workers, runtime.NumCPU())
	if workers > 0 {
		n = min(n, workers)
	}
	n = min(n, len(seeds))
	run := ctx
	if f.Timeout > 0 {
		var cancel context.CancelFunc
		run, cancel = context.WithTimeout(ctx, f.Timeout)
		defer cancel()
	}
	run, fail := context.WithCancelCause(run)
	defer fail(nil)
	env := f.Env
	if os.Getenv("GOMAXPROCS") == "" {
		// Each worker runs one simulation at a time: its own share of the
		// CPUs keeps the Go runtimes, and their collectors, off each
		// other. The share is of the farm's most workers, not this run's,
		// so pooled workers suit every run.
		env = append([]string{fmt.Sprintf("GOMAXPROCS=%d", max(1, runtime.NumCPU()/cmp.Or(f.Workers, runtime.NumCPU())))}, env...)
	}

	results := make([]SeedResult, len(seeds))
	done := make([]bool, len(seeds))
	var next, restarts, started atomic.Int64
	var wg sync.WaitGroup
	key := strings.Join(f.Command, "\x00") + "\x01" + strings.Join(env, "\x00")
	base := run
	if f.Pool != nil {
		if f.Pool.isClosed() {
			return rep, errPoolClosed
		}
		base = f.Pool.base()
	}
	for range n {
		wg.Go(func() {
			var w *worker
			var stop func() bool
			// release returns a healthy worker to the pool, or ends it.
			release := func() {
				if w != nil && f.Pool != nil && !w.waited && (stop == nil || stop()) {
					f.Pool.put(key, w)
				} else if w != nil {
					w.close()
				}
				w, stop = nil, nil
			}
			defer release()
			crashed := false
			for {
				i := int(next.Add(1) - 1)
				if i >= len(seeds) || run.Err() != nil {
					return
				}
				if w == nil && f.Pool != nil {
					w = f.Pool.get(key)
				}
				if w == nil {
					var err error
					if w, err = f.start(base, env); err != nil {
						if run.Err() == nil {
							fail(err)
						}
						return
					}
					started.Add(1)
					if crashed {
						restarts.Add(1)
					}
				}
				if f.Pool != nil && stop == nil {
					// A pooled process outlives the run: end it with the
					// run only if the run is cut short.
					w.sent, stop = false, context.AfterFunc(run, w.kill)
				}
				c, err := w.run(name, data, seeds[i])
				var refused refusedError
				switch {
				case run.Err() != nil:
					return
				case errors.As(err, &refused):
					fail(err)
					return
				case err != nil && f.Pool != nil && f.Pool.isClosed():
					fail(errPoolClosed)
					return
				case err != nil:
					c = Case{Name: name, Seed: seeds[i], Failure: err.Error()}
					release()
					crashed = true
				}
				results[i], done[i] = SeedResult{Seed: seeds[i], Case: c, Crashed: err != nil}, true
			}
		})
	}
	wg.Wait()
	if err := context.Cause(run); err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		return FarmReport{}, err
	}
	if err := ctx.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return FarmReport{}, err
	}
	rep = FarmReport{Workers: n, Started: int(started.Load()), Restarts: int(restarts.Load()), Results: make([]SeedResult, 0, len(seeds))}
	for i, ok := range done {
		if ok {
			rep.Results = append(rep.Results, results[i])
		}
	}
	rep.Trials, rep.Truncated = len(rep.Results), len(rep.Results) < len(seeds)
	rep.Elapsed = time.Since(start)
	return rep, nil
}

// refusedError is a job the worker answered with an error: an invalid
// request, which fails the whole run like it would fail [Host.RunSeed].
type refusedError struct{ msg string }

func (e refusedError) Error() string { return e.msg }

// worker is one worker process.
type worker struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	enc    *json.Encoder
	dec    *json.Decoder
	stderr *headBuffer
	sent   bool // the scenario went with an earlier job
	waited bool
	err    error // Wait's result
}

// start runs a worker process and waits for its ready line.
func (f Farm) start(ctx context.Context, env []string) (*worker, error) {
	cmd := exec.CommandContext(ctx, f.Command[0], f.Command[1:]...)
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = time.Second
	w := &worker{cmd: cmd, stderr: &headBuffer{max: 512}}
	cmd.Stderr = w.stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("cannot start a farm worker: %w", err)
	}
	w.in, w.enc, w.dec = in, json.NewEncoder(in), json.NewDecoder(bufio.NewReader(out))
	var r farmReply
	if err := w.dec.Decode(&r); err != nil || !r.Ready {
		why := r.Error
		if why == "" {
			why = w.exit()
		}
		w.close()
		return nil, fmt.Errorf("a farm worker did not start: %s", why)
	}
	return w, nil
}

// run sends one job and reads its reply. An error other than
// refusedError means the process died.
func (w *worker) run(name string, data []byte, seed uint64) (Case, error) {
	job := farmJob{Seed: seed}
	if !w.sent {
		job.Name, job.Data, w.sent = name, data, true
	}
	var r farmReply
	if err := w.enc.Encode(job); err != nil {
		return Case{}, w.crash()
	}
	if err := w.dec.Decode(&r); err != nil || (r.Case == nil && r.Error == "") {
		return Case{}, w.crash()
	}
	if r.Error != "" {
		return Case{}, refusedError{r.Error}
	}
	return *r.Case, nil
}

// kill ends the process at once; a reader of its output then fails.
func (w *worker) kill() { _ = w.cmd.Process.Kill() }

func (w *worker) crash() error {
	return errors.New("the farm worker running this seed died: " + w.exit())
}

// exit waits for the process and describes how it ended: its exit
// status, and the first line of a Go panic it wrote.
func (w *worker) exit() string {
	w.close()
	why := "exit status 0"
	if w.err != nil {
		why = w.err.Error()
	}
	if s := w.stderr.String(); strings.HasPrefix(s, "panic: ") {
		line, _, _ := strings.Cut(s, "\n")
		why += "; " + clip(line, 160)
	}
	return why
}

// close ends the process: its stdin closes, so an idle worker exits; one
// still running after a few seconds is killed.
func (w *worker) close() {
	if w == nil || w.waited {
		return
	}
	w.waited = true
	_ = w.in.Close()
	exited := make(chan error, 1)
	go func() { exited <- w.cmd.Wait() }()
	select {
	case w.err = <-exited:
	case <-time.After(5 * time.Second):
		_ = w.cmd.Process.Kill()
		w.err = <-exited
	}
}

// headBuffer keeps the first max bytes written to it.
type headBuffer struct {
	mu  sync.Mutex
	max int
	b   bytes.Buffer
}

func (h *headBuffer) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if room := h.max - h.b.Len(); room > 0 {
		h.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (h *headBuffer) String() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.b.String()
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n] + "…"
}

// ServeWorker is a farm worker's main loop: it loads the level once,
// writes a ready line to out, then answers each job line of in with one
// result line, until in ends.
func ServeWorker(ctx context.Context, level func() (*rooms.Bundle, error), in io.Reader, out io.Writer) error {
	h := NewHost("", level)
	return serveWorker(ctx, in, out, h.loadLevel, h.RunSeed)
}

func serveWorker(ctx context.Context, in io.Reader, out io.Writer, load func() error, run func(context.Context, string, []byte, uint64) (Case, error)) error {
	enc := json.NewEncoder(out)
	if err := load(); err != nil {
		_ = enc.Encode(farmReply{Error: err.Error()})
		return err
	}
	if err := enc.Encode(farmReply{Ready: true}); err != nil {
		return err
	}
	dec := json.NewDecoder(bufio.NewReader(in))
	var name string
	var data []byte
	for {
		var job farmJob
		if err := dec.Decode(&job); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if job.Data != nil {
			name, data = job.Name, job.Data
		}
		r := farmReply{}
		if c, err := run(ctx, name, data, job.Seed); err != nil {
			r.Error = err.Error()
		} else {
			r.Case = &c
		}
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
}

// RunSeed runs one scenario's bytes as [Host.Run] does without the
// mutation check, with the scenario's seed replaced by seed: one job of a
// farm.
func (h *Host) RunSeed(ctx context.Context, name string, data []byte, seed uint64) (Case, error) {
	if err := h.loadLevel(); err != nil {
		return Case{}, err
	}
	s := newSuite(h.b, false)
	parse := s.Parse
	s.Parse = func(r io.Reader) (autopilot.Scenario, error) {
		sc, err := parse(r)
		sc.Seed = seed
		return sc, err
	}
	c, _, err := s.RunData(ctx, name, data)
	return c, err
}

// loadLevel loads the level once, as [Host.Run] does.
func (h *Host) loadLevel() error {
	h.once.Do(func() {
		h.b, h.err = h.level()
		if h.err == nil && (h.b == nil || len(h.b.Scenes) == 0) {
			h.err = errors.New("missing level")
		}
	})
	return h.err
}
