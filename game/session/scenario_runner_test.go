package session_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Run the entire corpus here, including input-only mutations. Only the
// session test binary links the controller and navigation fault hooks.
func TestEveryScenarioMutationFails(t *testing.T) {
	files, err := filepath.Glob("../../testdata/scenarios/refgame/*.json")
	if err != nil || len(files) == 0 {
		t.Fatal("missing scenarios", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			f, err := os.Open(file)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			sc, err := autopilot.Parse(f)
			if err != nil || sc.Mutation == nil {
				t.Fatal("expected a scenario with a mutation", err)
			}
			m := sc.Mutation
			for _, hook := range append([]string{m.Hook}, m.Also...) {
				t.Run(hook, func(t *testing.T) {
					s, err := session.New(sc.Seed, settings.Defaults("en"))
					if err != nil {
						t.Fatal(err)
					}
					defer s.Close()
					p := autopilot.Pilot{Session: s, Step: s.Step}
					route := sc
					if hook == "skip-interaction" {
						route, err = sc.Mutated()
						if err != nil {
							t.Fatal(err)
						}
					} else {
						route.Steps = sc.Steps[:m.Step]
						if err := p.Run(route, false); err != nil {
							t.Fatal(err)
						}
						switch hook {
						case "swap-waypoints":
							s.SwapPatrolStopsForTest()
						case "no-wake-transition", "freeze-foreman", "bay-in-aisle":
							s.MutateDepotForTest(t, hook)
						case "ledge-on-walk", "seized-wheel":
							s.MutateYardForTest(t, hook)
						default:
							s.MutateSluiceForTest(t, hook)
						}
						route.Steps = sc.Steps[m.Step:]
					}
					err = p.Run(route, false)
					var failure *autopilot.PredicateFailure
					if !errors.As(err, &failure) || failure.Name != m.Expect {
						t.Fatalf("want predicate %s, got %v", m.Expect, err)
					}
					t.Logf("%s failed at tick %d: %v", failure.Name, s.Tick(), failure)
				})
			}
		})
	}
}
