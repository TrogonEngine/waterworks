package playtest

import (
	"context"
	"errors"

	runner "github.com/trogonengine/playtest"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
)

// Replay plays one scenario of the corpus as [RunSuite] does and returns
// its record. A non-nil seed replaces the scenario's own. With fault the
// authored mutation is applied to the run itself, so a scenario whose
// mutation matters fails on purpose at a known step, tick and hash.
func Replay(ctx context.Context, root string, level *rooms.Bundle, name string, seed *uint64, fault bool) (Case, error) {
	if level == nil || len(level.Scenes) == 0 {
		return Case{}, errors.New("missing level")
	}
	snapshot := *level
	snapshot.Stock = nil
	snapshot.Cache = nil
	suite := runner.Suite[autopilot.Scenario]{
		Parse: autopilot.Parse,
		Simulate: func(ctx context.Context, sc autopilot.Scenario, c *Case) error {
			if seed != nil {
				sc.Seed = *seed
			}
			m := sc.Mutation
			switch {
			case !fault:
				return simulate(ctx, &snapshot, sc, c)
			case m == nil:
				return errors.New("scenario has no authored fault")
			case m.Hook != "skip-interaction":
				return simulateFault(ctx, &snapshot, sc, m, c)
			}
			altered, err := sc.Mutated()
			if err != nil {
				return errors.New("cannot prepare input mutation")
			}
			return simulate(ctx, &snapshot, altered, c)
		},
	}
	var got Case
	err := suite.Run(ctx, directory(root), []string{name}, func(c Case, _ *Fault) { got = c })
	return got, err
}
