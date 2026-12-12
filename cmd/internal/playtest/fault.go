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
	f := &Fault{Hook: m.Hook, MutationStep: m.Step + 1, Expected: m.Expect}
	if m.Hook != "skip-interaction" {
		f.Status, f.Detail = Skipped, "requires a session test hook"
		return f
	}
	f.Status = Failed
	altered, err := sc.Mutated()
	if err != nil {
		f.Detail = "cannot prepare input mutation"
		return f
	}
	var branch Case
	err = simulate(ctx, level, altered, &branch)
	f.Step, f.Tick, f.Hash, f.Predicate = branch.Step, branch.Tick, branch.Hash, branch.Predicate
	if err == nil {
		f.Detail = "route still passed after the interaction was skipped"
		return f
	}
	f.Detail = err.Error()
	// A failed movement, an earlier predicate or a session shutdown error
	// must never be accepted as proof that this interaction matters.
	failure, ok := err.(*autopilot.PredicateFailure)
	if ok && failure.Name == f.Expected && branch.Step > f.MutationStep && sc.Steps[branch.Step-1].Assert == f.Expected {
		f.Status = Detected
	}
	return f
}
