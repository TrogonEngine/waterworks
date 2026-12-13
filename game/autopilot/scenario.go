package autopilot

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"uuid"

	"github.com/trogonengine/waterworks/game/session"
)

// Mutation selects a registered test hook and the exact predicate it must break.
type Mutation struct {
	Hook   string
	Step   int
	Expect string
	Also   []string `json:"also,omitempty"` // independent faults at the same boundary
}

type Scenario struct {
	Version  int  `json:"schema_version"`
	Capture  bool `json:"capture,omitempty"`
	Mutation *Mutation
	Name     string
	Seed     uint64
	World    string
	Rooms    []string
	Steps    []Step
}
type Step struct {
	Start      string // the first step only: a named spawn, before tick 1
	Hold       int    // hold interact down for this many ticks
	Walk       *[2]float32
	Face       *float32
	Interact   bool
	Drop       bool
	Wait       int
	Measure    string // bounded input sequence with a per-tick predicate
	Assert     string
	Checkpoint bool
}

func Parse(r io.Reader) (Scenario, error) {
	var sc Scenario
	limited := &io.LimitedReader{R: r, N: (1 << 20) + 1}
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sc); err != nil {
		return sc, err
	}
	if dec.Decode(new(any)) != io.EOF || limited.N == 0 || sc.Name == "" || sc.World != "play" || len(sc.Steps) == 0 || len(sc.Steps) > 2048 {
		return sc, fmt.Errorf("invalid scenario")
	}
	switch sc.Version {
	case 0:
		if sc.Capture || sc.Mutation != nil {
			return sc, fmt.Errorf("capture and mutation metadata require a versioned scenario")
		}
		// Legacy scenarios used an implicit omission of the last interaction.
		sc.Version = 1
		for i := len(sc.Steps) - 1; i >= 0; i-- {
			if !sc.Steps[i].Interact {
				continue
			}
			for _, next := range sc.Steps[i+1:] {
				if next.Assert != "" {
					sc.Mutation = &Mutation{Hook: "skip-interaction", Step: i, Expect: next.Assert}
					break
				}
			}
			break
		}
	case 1:
		if sc.Capture == (sc.Mutation != nil) {
			return sc, fmt.Errorf("expected either a capture route or a scenario mutation")
		}
	default:
		return sc, fmt.Errorf("unsupported scenario version %d", sc.Version)
	}
	if sc.Mutation != nil {
		if err := sc.validateMutation(); err != nil {
			return sc, err
		}
	}
	expected := []string{"waterworks", "sluice", "pumps", "gallery", "store", "maps", "depot", "yard"}
	if len(sc.Rooms) < 3 || len(sc.Rooms) > len(expected) || !slices.Equal(sc.Rooms, expected[:len(sc.Rooms)]) {
		return sc, fmt.Errorf("expected loaded Waterworks rooms")
	}
	for i, step := range sc.Steps {
		count := 0
		if step.Start != "" && (i != 0 || session.StartPosition(step.Start) == nil) {
			return sc, fmt.Errorf("step %d: unknown or late start %q", i, step.Start)
		}
		for _, v := range []bool{step.Start != "", step.Hold != 0, step.Walk != nil, step.Face != nil, step.Interact, step.Drop, step.Wait != 0, step.Measure != "", step.Assert != "", step.Checkpoint} {
			if v {
				count++
			}
		}
		if step.Measure != "" {
			switch step.Measure {
			case "stairs-walk", "stairs-run", "ramp-20", "drain-40", "chute-50", "steps-30", "block-45", "patrol-laps", "walk120", "perimeter":
			default:
				return sc, fmt.Errorf("unknown measurement %q", step.Measure)
			}
		}
		if count != 1 || step.Wait < 0 || step.Wait > 3600 || step.Hold < 0 || step.Hold > 600 {
			return sc, fmt.Errorf("step %d needs one bounded operation", i)
		}
	}
	return sc, nil
}

// A simulation fault must target the exact interval it is expected to
// break. The session test binary owns the actual simulation hooks.
func (sc Scenario) validateMutation() error {
	m := sc.Mutation
	if m == nil || m.Step < 0 || m.Step >= len(sc.Steps) || m.Expect == "" {
		return fmt.Errorf("invalid mutation target or expected predicate")
	}
	step := sc.Steps[m.Step]
	if m.Hook == "skip-interaction" {
		if !step.Interact || len(m.Also) != 0 || !slices.ContainsFunc(sc.Steps[m.Step+1:], func(s Step) bool { return s.Assert == m.Expect }) {
			return fmt.Errorf("expected an interaction followed by %q", m.Expect)
		}
		return nil
	}
	// A simulation fault is applied before its step. It must break that
	// step's measurement or a later assertion.
	later := slices.ContainsFunc(sc.Steps[m.Step:], func(s Step) bool { return s.Assert == m.Expect })
	if step.Measure != m.Expect && !later || len(m.Also) > 1 || slices.Contains(m.Also, m.Hook) {
		return fmt.Errorf("invalid simulation mutation at step %d", m.Step)
	}
	for _, hook := range append([]string{m.Hook}, m.Also...) {
		var target string
		switch hook {
		case "risers-40", "snap-half":
			target = "stairs-run"
		case "max-slope-30":
			target = "drain-40"
		case "step-height-50":
			target = "block-45"
		case "swap-waypoints":
			target = "patrol-laps"
		case "bay-in-aisle":
			target = "walk120"
		case "no-wake-transition":
			target = "tenders-awake"
		case "freeze-foreman":
			target = "crank"
		case "ledge-on-walk":
			target = "perimeter"
		case "seized-wheel":
			target = "wheel"
		}
		if target != m.Expect {
			return fmt.Errorf("invalid hook %q for %q", hook, m.Expect)
		}
	}
	return nil
}

// Mutated returns a disposable input-only route. Simulation mutations
// need a test session and are never applied during normal replay.
func (sc Scenario) Mutated() (Scenario, error) {
	if err := sc.validateMutation(); err != nil {
		return Scenario{}, err
	}
	if sc.Mutation.Hook != "skip-interaction" {
		return Scenario{}, fmt.Errorf("mutation %q requires a simulation hook", sc.Mutation.Hook)
	}
	sc.Steps = slices.Clone(sc.Steps)
	sc.Steps[sc.Mutation.Step] = Step{Wait: 1}
	sc.Mutation = nil
	return sc, nil
}

type PredicateFailure struct{ Name, Detail string }

func (f *PredicateFailure) Error() string { return f.Detail }

func (p Pilot) Run(sc Scenario, restore bool) error {
	for i, step := range sc.Steps {
		if err := p.RunStep(step, restore); err != nil {
			return fmt.Errorf("%s step %d at tick %d: %w", sc.Name, i+1, p.Session.Tick(), err)
		}
	}
	return nil
}

// RunStep executes one validated scenario step with the same checks as Run.
// With restore enabled, a checkpoint step plays a disposable branch and
// verifies that the simulation rewinds to the captured tick and hash.
func (p Pilot) RunStep(step Step, restore bool) error {
	switch {
	case step.Start != "":
		return p.Session.PlaceKeeper(step.Start)
	case step.Hold != 0:
		return p.Hold(step.Hold)
	case step.Measure != "":
		return p.measure(step.Measure)
	case step.Walk != nil:
		return p.Walk(step.Walk[0], step.Walk[1], true, 600)
	case step.Face != nil:
		return p.Face(*step.Face)
	case step.Drop:
		return p.send(session.Frame{Command: session.Drop})
	case step.Interact:
		return p.Interact()
	case step.Wait != 0:
		return p.Wait(step.Wait)
	case step.Checkpoint:
		if restore {
			c, err := p.Session.Checkpoint()
			if err != nil {
				return err
			}
			// Advance a disposable branch outside the recorder. A no-op
			// restore must fail even when the checkpoint is taken at rest.
			at, hash := p.Session.Tick(), p.Session.Hash()
			for range 75 {
				if err := p.Session.Step(session.Frame{Tick: p.Session.Tick() + 1, Forward: 1}); err != nil {
					return err
				}
			}
			if err := p.Session.Restore(c); err != nil {
				return err
			}
			if p.Session.Tick() != at || p.Session.Hash() != hash {
				return fmt.Errorf("checkpoint mismatch after rewind to tick %d", at)
			}
			return nil
		}
		return nil
	}
	h := p.Session.Hall()
	switch step.Assert {
	case "dropped":
		if !h.Carrying && h.Dropped != ([3]float32{}) && p.Session.Target() == session.Fuse {
			return nil
		}
	case "unpowered":
		if !h.Powered && h.Door == 0 {
			return nil
		}
	case "powered":
		if h.Powered {
			return nil
		}
	case "plate":
		if h.OnPlate {
			return nil
		}
	case "open":
		if h.Door == 60 {
			return nil
		}
	case "closed":
		if h.Door == 0 {
			return nil
		}
	case "fuse":
		if p.Session.Target() == session.Fuse {
			return nil
		}
	case "carrying":
		if h.Carrying {
			return nil
		}
	case "socket":
		if p.Session.Target() == session.Socket {
			return nil
		}
	case "book":
		if p.Session.AtBook() {
			return nil
		}
	case "valve-reset":
		if h.Valves.Reset > 0 && h.Valves.Progress == 0 && h.Valves.Gate == 0 {
			return nil
		}
	case "valve-first":
		if h.Valves.Progress == 1 && h.Valves.Gate == 0 {
			return nil
		}
	case "valves-solved":
		if h.Valves.Progress == 3 {
			return nil
		}
	case "depot":
		if h.Valves.Progress == 3 && h.Valves.Gate == 60 && p.Session.Position()[2] < -44.9 {
			return nil
		}
	case "sample":
		if p.Session.NearSample() {
			return nil
		}
	case "bottle":
		if h.Store.Carry == p.Session.SampleID() && h.Store.Carry != (uuid.UUID{}) {
			return nil
		}
	case "analysed":
		if h.Store.Analysed {
			return nil
		}
	case "decoy-reach":
		if p.Session.Reachable() > 0 {
			return nil
		}
	case "decoy":
		if p.Session.Carried() > 0 {
			return nil
		}
	case "hands-empty":
		if h.Store.Carry == (uuid.UUID{}) && !h.Store.Analysed && h.Store.Spent == 0 {
			return nil
		}
	case "rejected":
		if h.Store.Spent != 0 && h.Store.Carry == (uuid.UUID{}) && !h.Store.Analysed {
			return nil
		}
	case "gallery":
		if h.Gallery.Solved() && h.Gallery.Columns == [4]int{8, 8, 8, 8} {
			return nil
		}
	case "hub-doors-open":
		if h.Gallery.Gate == 60 && h.Store.Doors == [2]int{30, 0} {
			return nil
		}
	case "inside-vestibule":
		if p.Session.Position()[0] > 12.5 && h.Store.ToStore && h.Store.Doors[1] == 0 {
			return nil
		}
	case "pumps":
		if h.Pumps && !h.Carrying {
			return nil
		}
	case "switch":
		if p.Session.AtSwitch() {
			return nil
		}
	case "thrown":
		if h.Depot.Thrown() {
			return nil
		}
	case "tenders-awake":
		if h.Depot.Awake() == session.DepotTenders {
			return nil
		}
	case "tenders-idle":
		if h.Depot.Idle() == session.DepotTenders {
			return nil
		}
	case "crank":
		if h.Depot.Crank {
			return nil
		}
	case "wheel":
		if h.Yard.Turned() {
			return nil
		}
	case "water-full":
		if h.Yard.Full() && p.Session.YardWater() == session.RiseTop {
			return nil
		}
	case "credits":
		if h.Yard.Credits() {
			return nil
		}
	default:
		return fmt.Errorf("unknown predicate %q", step.Assert)
	}
	return &PredicateFailure{step.Assert, fmt.Sprintf("expected %s at %v, got %+v", step.Assert, p.Session.Position(), h)}
}
