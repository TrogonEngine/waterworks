package playtest

import (
	"context"
	"errors"
	"fmt"

	runner "github.com/trogonengine/trogon/playtest"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
)

// maxTraceTicks bounds one capture to 512 KiB of hashes. A longer run
// keeps its first ticks.
const maxTraceTicks = 1 << 16

// Trace is the capture of one run: the state hash after every tick and
// the tick on which each step ended. A failing run is compared with the
// trace of the same route's last passing run. Treat it as read-only.
type Trace struct {
	Hashes      []uint64 // Hashes[i] is the hash after tick i+1
	Ends        []uint64 // Ends[i] is the tick on which step i+1 ended
	Actions     []string // Actions[i] describes step i+1
	Checks      []int    // steps whose assertion held
	Checkpoints []int    // steps that verified a checkpoint
	// Cut marks a capture that stops before its run did: the run was
	// longer than the bound or advanced ticks outside the recorder.
	Cut bool
	// A compact input and objective snapshot for the lab. Only an explicit
	// comparison retains full input frames for a checkpoint replay.
	states  []observation
	capture *recording
}

func (t *Trace) record(tick, hash uint64) {
	if t.Cut || tick != uint64(len(t.Hashes))+1 || len(t.Hashes) >= maxTraceTicks {
		t.Cut = true
		return
	}
	t.Hashes = append(t.Hashes, hash)
}

// Ticks returns the number of captured ticks.
func (t *Trace) Ticks() uint64 {
	if t == nil {
		return 0
	}
	return uint64(len(t.Hashes))
}

// Step returns the one-based step that ran tick and its description, or
// zero when the capture has no such step.
func (t *Trace) Step(tick uint64) (int, string) {
	if t == nil || tick == 0 {
		return 0, ""
	}
	for i, end := range t.Ends {
		if end >= tick {
			return i + 1, t.Actions[i]
		}
	}
	return 0, ""
}

// Last returns the last of steps, which must be ascending, at or before
// step, and the tick on which it ended. Zero means none. Pass
// [Trace.Checks] or [Trace.Checkpoints].
func (t *Trace) Last(steps []int, step int) (int, uint64) {
	if t == nil {
		return 0, 0
	}
	for i := len(steps) - 1; i >= 0; i-- {
		if s := steps[i]; s >= 1 && s <= step && s <= len(t.Ends) {
			return s, t.Ends[s-1]
		}
	}
	return 0, 0
}

// Change locates the first tick at which a run left its baseline.
type Change struct {
	// Tick is the first tick whose state differs, zero when none does
	// within the ticks both captures hold.
	Tick uint64
	// Matched is the last tick on which both captures agree.
	Matched uint64
}

// FirstChange compares two captures tick by tick. A missing baseline
// matches no tick. Captures that agree until one of them ends report no
// changed tick, only how far they matched.
func FirstChange(base, run *Trace) Change {
	if base == nil || run == nil {
		return Change{}
	}
	n := min(len(base.Hashes), len(run.Hashes))
	for i := range n {
		if base.Hashes[i] != run.Hashes[i] {
			return Change{Tick: uint64(i) + 1, Matched: uint64(i)}
		}
	}
	return Change{Matched: uint64(n)}
}

// RunTraced is [Run] that also hands the reporter each run's capture.
// A case that could not start has an empty trace.
func RunTraced(ctx context.Context, root string, level *rooms.Bundle, names []string, report func(Case, *Trace)) error {
	if report == nil {
		return errors.New("missing scenario reporter")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if level == nil || len(level.Scenes) == 0 {
		return errors.New("missing level")
	}
	// The suite reports each case right after simulating it, so one
	// trace at a time is enough.
	var last *Trace
	return tracedSuite(level, &last).Run(ctx, directory(root), names, func(c Case, _ *Fault) {
		t := last
		if t == nil {
			t = &Trace{}
		}
		last = nil
		report(c, t)
	})
}

// TraceData is [RunTraced] for one scenario given as bytes, which it
// runs as [runner.Suite.RunData] does. The error is for an invalid
// request, a missing level or cancellation.
func TraceData(ctx context.Context, level *rooms.Bundle, name string, data []byte) (Case, *Trace, error) {
	if level == nil || len(level.Scenes) == 0 {
		return Case{}, nil, errors.New("missing level")
	}
	var last *Trace
	c, _, err := tracedSuite(level, &last).RunData(ctx, name, data)
	if last == nil {
		last = &Trace{}
	}
	return c, last, err
}

// tracedSuite captures each run into a new trace at *last.
func tracedSuite(level *rooms.Bundle, last **Trace) runner.Suite[autopilot.Scenario] {
	snapshot := snapshotOf(level)
	return runner.Suite[autopilot.Scenario]{
		Parse: autopilot.Parse,
		Simulate: func(ctx context.Context, sc autopilot.Scenario, c *Case) error {
			*last = &Trace{}
			return play(ctx, snapshot, sc, nil, c, *last)
		},
	}
}

// departure describes where a run that failed at tick failed first left
// its baseline, for the failure message.
func departure(base, run *Trace, failed uint64) string {
	change := FirstChange(base, run)
	if change.Tick == 0 {
		return fmt.Sprintf("matched the baseline through tick %d", change.Matched)
	}
	s := fmt.Sprintf("first changed tick %d, %d ticks before the failure", change.Tick, failed-min(failed, change.Tick))
	step, action := run.Step(change.Tick)
	_, was := base.Step(change.Tick)
	switch {
	case step == 0 || was == "":
		return s
	case action == was:
		return fmt.Sprintf("%s, during step %d: %s", s, step, action)
	}
	return fmt.Sprintf("%s: step %d ran %s where the baseline ran %s", s, step, action, was)
}
