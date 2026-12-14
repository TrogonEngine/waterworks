// Package playtest runs the project's scenario corpus without a window.
// Reports contain measured state and input metadata, not scene files.
package playtest

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	runner "github.com/trogonengine/playtest"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type Case = runner.Case
type Fault = runner.Fault

const (
	Detected = runner.Detected
	Failed   = runner.Failed
	Skipped  = runner.Skipped
)

func directory(root string) string {
	return filepath.Join(root, "testdata", "scenarios", "refgame")
}

// Files lists the Waterworks scenario corpus.
func Files(root string) ([]string, error) {
	return runner.Files(directory(root))
}

// Run collects individual failures, continuing with a fresh session for
// each scenario. Caller-provided level data must remain stable during Run.
func Run(ctx context.Context, root string, level *rooms.Bundle, names []string, report func(Case)) error {
	if report == nil {
		return errors.New("missing scenario reporter")
	}
	return RunSuite(ctx, root, level, names, false, func(c Case, _ *Fault) { report(c) })
}

// RunSuite optionally verifies each input-only fault after the corresponding
// original route passes. The same parsed input feeds both simulations. The
// callback receives nil fault evidence when checks are disabled.
func RunSuite(ctx context.Context, root string, level *rooms.Bundle, names []string, checkFaults bool, report func(Case, *Fault)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if level == nil || len(level.Scenes) == 0 {
		return errors.New("missing level")
	}
	return NewSuite(level, Options{CheckFaults: checkFaults}).Run(ctx, directory(root), names, report)
}

// Options change how a [NewSuite] runs each scenario.
type Options struct {
	// CheckFaults verifies each input-only fault after its route passes.
	CheckFaults bool
	// Fault applies the scenario's authored fault to the run itself, so
	// a scenario whose fault matters fails on purpose at a known step,
	// tick and hash.
	Fault bool
	// Baseline is the capture of a passing run of the same route. A
	// failure then also names the first tick at which the run left it.
	Baseline *Trace
}

// NewSuite binds the corpus to a snapshot of level, which must hold the
// level's scenes.
func NewSuite(level *rooms.Bundle, o Options) runner.Suite[autopilot.Scenario] {
	snapshot := snapshotOf(level)
	suite := runner.Suite[autopilot.Scenario]{
		Parse: autopilot.Parse,
		Simulate: func(ctx context.Context, sc autopilot.Scenario, c *Case) error {
			var fault *autopilot.Mutation
			if o.Fault {
				m := sc.Mutation
				switch {
				case m == nil:
					return errors.New("scenario has no authored fault")
				case m.Hook != "skip-interaction":
					fault = m
				default:
					altered, err := sc.Mutated()
					if err != nil {
						return errors.New("cannot prepare input mutation")
					}
					sc = altered
				}
			}
			if o.Baseline == nil {
				return play(ctx, snapshot, sc, fault, c, nil)
			}
			var run Trace
			err := play(ctx, snapshot, sc, fault, c, &run)
			if err != nil {
				err = fmt.Errorf("%w; %s", err, departure(o.Baseline, &run, c.Tick))
			}
			return err
		},
	}
	if o.CheckFaults {
		suite.CheckFault = func(ctx context.Context, sc autopilot.Scenario) Fault {
			return *checkInteraction(ctx, snapshot, sc)
		}
	}
	return suite
}

// snapshotOf keeps the editor's inventory cache independent from the
// worker.
func snapshotOf(level *rooms.Bundle) *rooms.Bundle {
	if level == nil {
		return &rooms.Bundle{}
	}
	snapshot := *level
	snapshot.Stock = nil
	snapshot.Cache = nil
	return &snapshot
}

func simulate(ctx context.Context, level *rooms.Bundle, sc autopilot.Scenario, c *Case) error {
	return simulateFault(ctx, level, sc, nil, c)
}

// simulateFault plays sc in a fresh session. A non-nil fault is applied
// to the session just before its zero-based step, as the session tests do.
func simulateFault(ctx context.Context, level *rooms.Bundle, sc autopilot.Scenario, fault *autopilot.Mutation, c *Case) error {
	return play(ctx, level, sc, fault, c, nil)
}

// play is [simulateFault] that also fills a non-nil trace.
func play(ctx context.Context, level *rooms.Bundle, sc autopilot.Scenario, fault *autopilot.Mutation, c *Case, trace *Trace) (err error) {
	c.Seed = sc.Seed
	s, err := session.NewLevel(sc.Seed, settings.Defaults("en"), level)
	if err != nil {
		return err
	}
	defer func() {
		c.Tick = s.Tick()
		c.Hash = fmt.Sprintf("%016x", s.Hash())
		if closeErr := s.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	pilot := autopilot.Pilot{Session: s, Step: func(frame session.Frame) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.Step(frame); err != nil {
			return err
		}
		if trace != nil {
			trace.record(s.Tick(), s.Hash())
		}
		return nil
	}}
	var history [3]string
	for i, step := range sc.Steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		c.Step = i + 1
		if fault != nil && fault.Step == i {
			if err := s.ApplyFault(fault.Hook); err != nil {
				c.Action = "Apply fault"
				return err
			}
		}
		if len(step.Assert) > 64 || strings.ContainsAny(step.Assert, "\r\n") {
			c.Action = "Check predicate"
			return errors.New("invalid predicate name")
		}
		c.Action = describe(step)
		err := pilot.RunStep(step, true)
		if trace != nil {
			trace.Ends = append(trace.Ends, s.Tick())
			trace.Actions = append(trace.Actions, c.Action)
			switch {
			case err != nil:
			case step.Checkpoint:
				trace.Checkpoints = append(trace.Checkpoints, c.Step)
			case step.Assert != "":
				trace.Checks = append(trace.Checks, c.Step)
			}
		}
		if err != nil {
			c.Previous = strings.TrimSpace(strings.Join(history[:], " "))
			var f *autopilot.PredicateFailure
			if errors.As(err, &f) {
				c.Predicate = f.Name
				if step.Assert != "" {
					// The lower-level assertion diagnostic includes the full Hall.
					// Send only the failed condition and the measured location.
					pos := s.Position()
					return &autopilot.PredicateFailure{Name: f.Name, Detail: fmt.Sprintf("expected %s at (%.2f, %.2f, %.2f)", f.Name, pos[0], pos[1], pos[2])}
				}
			}
			return err
		}
		history = [3]string{history[1], history[2], fmt.Sprintf("%d. %s (tick %d)", c.Step, c.Action, s.Tick())}
	}
	return nil
}

func describe(s autopilot.Step) string {
	switch {
	case s.Walk != nil:
		return fmt.Sprintf("Walk to (%g, %g)", s.Walk[0], s.Walk[1])
	case s.Face != nil:
		return fmt.Sprintf("Face %.3g rad", *s.Face)
	case s.Drop:
		return "Drop item"
	case s.Interact:
		return "Interact"
	case s.Wait == 1:
		return "Wait 1 tick"
	case s.Wait > 0:
		return fmt.Sprintf("Wait %d ticks", s.Wait)
	case s.Checkpoint:
		return "Verify checkpoint"
	case s.Measure != "":
		return "Measure " + strings.ReplaceAll(s.Measure, "-", " ")
	default:
		return "Check " + strings.ReplaceAll(s.Assert, "-", " ")
	}
}
