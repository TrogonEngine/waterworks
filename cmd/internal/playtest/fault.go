package playtest

import (
	"context"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
)

func checkInteraction(ctx context.Context, level *rooms.Bundle, sc autopilot.Scenario) *Fault {
	m := sc.Mutation
	if m == nil {
		return &Fault{Status: Skipped, Detail: "capture without a mutation"}
	}
	f := &Fault{Hook: m.Hook, MutationStep: m.Step + 1, Expected: m.Expect, Status: Failed}
	skip := m.Hook == "skip-interaction"
	var branch Case
	var err error
	if skip {
		altered, mutErr := sc.Mutated()
		if mutErr != nil {
			f.Detail = "cannot prepare input mutation"
			return f
		}
		err = simulate(ctx, level, altered, &branch)
	} else {
		// A simulation fault is applied to a fresh session just before its
		// step. Only m.Hook decides the status; the session tests check
		// the hooks in m.Also, each on its own.
		err = simulateFault(ctx, level, sc, m, &branch)
	}
	f.Step, f.Tick, f.Hash, f.Predicate = branch.Step, branch.Tick, branch.Hash, branch.Predicate
	if err == nil {
		f.Detail = "route still passed after the interaction was skipped"
		if !skip {
			f.Detail = "route still passed under the fault"
		}
		return f
	}
	f.Detail = err.Error()
	// A failed movement, an earlier predicate or a session shutdown error
	// must never be accepted as proof that this mutation matters. A skipped
	// interaction must break a later assertion; a simulation fault breaks
	// its own step's measurement or a later assertion.
	failure, ok := err.(*autopilot.PredicateFailure)
	if !ok || failure.Name != f.Expected || branch.Step < f.MutationStep {
		return f
	}
	at := sc.Steps[branch.Step-1]
	switch {
	case skip && at.Assert == f.Expected && branch.Step > f.MutationStep,
		!skip && (at.Assert == f.Expected || at.Measure == f.Expected):
		f.Status = Detected
	}
	return f
}
