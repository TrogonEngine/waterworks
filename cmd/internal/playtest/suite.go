// Package playtest runs the project's scenario corpus without a window.
// Reports contain measured state and input metadata, not scene files.
package playtest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Case describes the final attempted step (one-based). Step zero means
// the scenario could not start. Hash and tick come from this simulation.
type Case struct {
	Name         string `json:"name"`
	ScenarioHash string `json:"scenario_hash,omitempty"` // SHA-256 of the validated input bytes
	Seed         uint64 `json:"seed"`
	Tick         uint64 `json:"tick"`
	Hash         string `json:"hash,omitempty"`
	Step         int    `json:"step"`
	Action       string `json:"action,omitempty"`
	Predicate    string `json:"predicate,omitempty"`
	Previous     string `json:"previous_actions,omitempty"`
	Failure      string `json:"failure,omitempty"`
}

func (c Case) Evidence() string {
	b, _ := json.Marshal(c)
	return string(b)
}

func directory(root string) string {
	return filepath.Join(root, "testdata", "scenarios", "refgame")
}

func validName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\") && filepath.IsLocal(s)
}

// Files returns scenario stems in lexical order, excluding links.
func Files(root string) ([]string, error) {
	entries, err := os.ReadDir(directory(root))
	if err != nil {
		return nil, errors.New("cannot open testdata/scenarios/refgame")
	}
	var out []string
	for _, f := range entries {
		name, ok := strings.CutSuffix(f.Name(), ".json")
		if ok && f.Type().IsRegular() && validName(name) {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no scenarios in testdata/scenarios/refgame")
	}
	return out, nil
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
	if report == nil || len(names) == 0 {
		return errors.New("missing scenario list or reporter")
	}
	for _, name := range names {
		if !validName(name) {
			return errors.New("invalid scenario name")
		}
	}
	dir, err := os.OpenRoot(directory(root))
	if err != nil {
		return errors.New("cannot open scenario directory")
	}
	defer dir.Close()
	// Keep the editor's inventory cache independent from the worker.
	snapshot := *level
	snapshot.Stock = nil
	snapshot.Cache = nil
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		c := Case{Name: name}
		sc, err := readScenario(dir, &c)
		if err == nil {
			err = simulate(ctx, &snapshot, sc, &c)
		}
		var f *Fault
		if err != nil {
			c.Failure = err.Error()
		}
		if checkFaults && ctx.Err() == nil {
			if err != nil {
				f = &Fault{Status: Skipped, Detail: "baseline failed"}
			} else {
				f = checkInteraction(ctx, &snapshot, sc)
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		report(c, f)
	}
	return ctx.Err()
}

func readScenario(dir *os.Root, c *Case) (autopilot.Scenario, error) {
	path := c.Name + ".json"
	info, err := dir.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return autopilot.Scenario{}, errors.New("scenario file unavailable")
	}
	f, err := dir.Open(path)
	if err != nil {
		return autopilot.Scenario{}, errors.New("cannot open scenario")
	}
	// Parse enforces the scenario size and step limits.
	digest := sha256.New()
	sc, err := autopilot.Parse(io.TeeReader(f, digest))
	if closeErr := f.Close(); closeErr != nil {
		return autopilot.Scenario{}, errors.New("cannot close scenario")
	}
	if err != nil {
		// Decode errors may quote untrusted contents of arbitrary size.
		return autopilot.Scenario{}, errors.New("invalid scenario file")
	}
	c.ScenarioHash = fmt.Sprintf("%x", digest.Sum(nil))
	return sc, nil
}

func simulate(ctx context.Context, level *rooms.Bundle, sc autopilot.Scenario, c *Case) (err error) {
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
		return s.Step(frame)
	}}
	var history [3]string
	for i, step := range sc.Steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		c.Step = i + 1
		if len(step.Assert) > 64 || strings.ContainsAny(step.Assert, "\r\n") {
			c.Action = "Check predicate"
			return errors.New("invalid predicate name")
		}
		c.Action = describe(step)
		if err := pilot.RunStep(step, true); err != nil {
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
