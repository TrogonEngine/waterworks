package playtest

import (
	"context"
	"errors"
	"fmt"

	runner "github.com/trogonengine/trogon/playtest"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// The editor retains one additional byte per tick. A replay comparison needs
// the complete inputs, but only for the duration of this command.
type observation uint8

const (
	interact observation = 1 << iota
	carrying
	pumps
	powered
	onPlate
)

type recording struct {
	frames   []session.Frame
	scenario autopilot.Scenario
}

func (t *Trace) observe(s *session.Session, f session.Frame) {
	t.record(s.Tick(), s.Hash())
	if t.Cut {
		return
	}
	h := s.Hall()
	var bits observation
	if f.Interact {
		bits |= interact
	}
	if h.Carrying {
		bits |= carrying
	}
	if h.Pumps {
		bits |= pumps
	}
	if h.Powered {
		bits |= powered
	}
	if h.OnPlate {
		bits |= onPlate
	}
	t.states = append(t.states, bits)
	if t.capture != nil {
		t.capture.frames = append(t.capture.frames, f)
	}
}

type FieldChange struct {
	Name     string `json:"field"`
	Expected bool   `json:"expected"`
	Actual   bool   `json:"actual"`
}

// ChangedFields only reports directly observed values. A state hash can
// differ even if all these fields agree.
func ChangedFields(base, run *Trace, tick uint64) []FieldChange {
	if tick == 0 || base == nil || run == nil || tick > uint64(min(len(base.states), len(run.states))) {
		return nil
	}
	a, b := base.states[tick-1], run.states[tick-1]
	var changed []FieldChange
	for i, name := range []string{"input.interact", "hall.carrying", "hall.pumps", "hall.powered", "hall.on_plate"} {
		mask := observation(1 << i)
		if (a^b)&mask != 0 {
			changed = append(changed, FieldChange{name, a&mask != 0, b&mask != 0})
		}
	}
	return changed
}

type TickComparison struct {
	Tick          uint64        `json:"tick"`
	ExpectedHash  string        `json:"expected_hash"`
	ActualHash    string        `json:"actual_hash"`
	ExpectedInput session.Frame `json:"expected_input"`
	ActualInput   session.Frame `json:"actual_input"`
	Fields        []FieldChange `json:"changes,omitempty"`
}

type Comparison struct {
	Content    string           `json:"content_sha256"`
	Baseline   Case             `json:"baseline"`
	Variant    Case             `json:"variant"`
	Matched    uint64           `json:"matched_ticks"`
	First      uint64           `json:"first_changed_tick,omitempty"`
	Window     []TickComparison `json:"window,omitempty"`
	Incomplete bool             `json:"incomplete_capture"`
	Checkpoint uint64           `json:"checkpoint_tick"`
	Replayed   bool             `json:"replayed_variant"`
	Control    *Control         `json:"control,omitempty"`
}

type Control struct {
	ChangedTick uint64 `json:"replaced_input_tick"`
	Matches     bool   `json:"matches_baseline_every_tick"`
	Hash        string `json:"final_hash"`
	Passed      string `json:"restored_predicate,omitempty"`
}

// CompareRoutes runs two supplied versions of the same route without
// modifying the project. A failing predicate is a measured outcome.
func CompareRoutes(ctx context.Context, level *rooms.Bundle, name string, original, variant []byte) (Comparison, error) {
	var report Comparison
	if level == nil || len(level.Scenes) == 0 {
		return report, errors.New("missing level")
	}
	snapshot := *level
	snapshot.Stock, snapshot.Cache = nil, nil
	report.Content = fmt.Sprintf("%x", rooms.ContentHash(level))
	capture := func(data []byte) (Case, *Trace, error) {
		trace := &Trace{capture: &recording{}}
		suite := runner.Suite[autopilot.Scenario]{Parse: autopilot.Parse,
			Simulate: func(ctx context.Context, sc autopilot.Scenario, c *Case) error {
				trace.capture.scenario = sc
				return play(ctx, &snapshot, sc, nil, c, trace)
			},
		}
		c, _, err := suite.RunData(ctx, name, data)
		if err == nil && c.Failure != "" && c.Predicate == "" {
			err = errors.New(c.Failure)
		}
		return c, trace, err
	}
	var base, run *Trace
	var err error
	report.Baseline, base, err = capture(original)
	if err != nil {
		return report, err
	}
	if report.Baseline.Failure != "" {
		return report, errors.New("baseline failed: " + report.Baseline.Failure)
	}
	report.Variant, run, err = capture(variant)
	if err != nil {
		return report, err
	}
	if report.Baseline.Seed != report.Variant.Seed || base.capture.scenario.Name != run.capture.scenario.Name {
		return report, errors.New("route name and seed must match")
	}
	report.compare(base, run)
	if report.Incomplete || report.First == 0 {
		return report, nil
	}
	err = report.replay(ctx, &snapshot, base, run)
	return report, err
}

func (r *Comparison) compare(base, run *Trace) {
	ch := FirstChange(base, run)
	r.First, r.Matched = ch.Tick, ch.Matched
	r.Incomplete = base == nil || run == nil || base.Cut || run.Cut || base.capture == nil || run.capture == nil ||
		uint64(len(base.capture.frames)) != base.Ticks() || uint64(len(run.capture.frames)) != run.Ticks()
	if r.First == 0 || r.Incomplete {
		return
	}
	for _, step := range run.Checkpoints {
		if at := run.Ends[step-1]; at < r.First {
			r.Checkpoint = at
		}
	}
	start := max(int(r.First)-3, 1)
	end := min(int(r.First)+3, len(base.Hashes), len(run.Hashes))
	for t := start; t <= end; t++ {
		i := t - 1
		r.Window = append(r.Window, TickComparison{uint64(t), fmt.Sprintf("%016x", base.Hashes[i]), fmt.Sprintf("%016x", run.Hashes[i]), base.capture.frames[i], run.capture.frames[i], ChangedFields(base, run, uint64(t))})
	}
}

// Restore the last checkpoint preceding the first change, checking the
// variant tick by tick. Replace just one input on a separate branch.
// Never infer that a difference was causal from a hash alone.
func (r *Comparison) replay(ctx context.Context, level *rooms.Bundle, base, run *Trace) (err error) {
	s, err := session.NewLevel(r.Variant.Seed, settings.Defaults("en"), level)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	sc := run.capture.scenario
	if start := sc.Steps[0].Start; start != "" {
		if err := s.PlaceKeeper(start); err != nil {
			return err
		}
	}
	step := func(f session.Frame) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.Step(f); err != nil {
			return err
		}
		if s.Hash() != run.Hashes[f.Tick-1] {
			return fmt.Errorf("variant replay diverged at tick %d", f.Tick)
		}
		return nil
	}
	for _, f := range run.capture.frames[:r.Checkpoint] {
		if err := step(f); err != nil {
			return err
		}
	}
	cp, err := s.Checkpoint()
	if err != nil {
		return err
	}
	// Advance once so even the first branch must actually restore.
	if err := step(run.capture.frames[r.Checkpoint]); err != nil {
		return err
	}
	if err := s.Restore(cp); err != nil {
		return err
	}
	for _, f := range run.capture.frames[r.Checkpoint:] {
		if err := step(f); err != nil {
			return err
		}
	}
	r.Replayed = true
	if base.capture.frames[r.First-1] == run.capture.frames[r.First-1] {
		return nil
	}
	if err := s.Restore(cp); err != nil {
		return err
	}
	control := &Control{ChangedTick: r.First, Matches: base.Ticks() == run.Ticks()}
	for _, f := range run.capture.frames[r.Checkpoint:] {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.Tick == r.First {
			f = base.capture.frames[r.First-1]
		}
		if err := s.Step(f); err != nil {
			return err
		}
		if f.Tick > base.Ticks() || s.Hash() != base.Hashes[f.Tick-1] {
			control.Matches = false
		}
	}
	control.Hash = fmt.Sprintf("%016x", s.Hash())
	if r.Variant.Predicate != "" {
		last := sc.Steps[r.Variant.Step-1]
		pilot := autopilot.Pilot{Session: s, Step: s.Step}
		if last.Assert == r.Variant.Predicate && pilot.RunStep(last, false) == nil {
			control.Passed = last.Assert
		}
	}
	r.Control = control
	return nil
}
