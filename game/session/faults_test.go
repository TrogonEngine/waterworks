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

// TestApplyFaultMatchesTestHooks plays every simulation fault of the
// corpus twice, once through ApplyFault and once through the session's
// *ForTest hooks, and requires the same failure, tick and state hash.
func TestApplyFaultMatchesTestHooks(t *testing.T) {
	files, err := filepath.Glob("../../testdata/scenarios/refgame/*.json")
	if err != nil || len(files) == 0 {
		t.Fatal("missing scenarios", err)
	}
	hooks := 0
	for _, file := range files {
		sc := parseScenario(t, file)
		m := sc.Mutation
		if m == nil || m.Hook == "skip-interaction" {
			continue
		}
		for _, hook := range append([]string{m.Hook}, m.Also...) {
			hooks++
			t.Run(sc.Name+"/"+hook, func(t *testing.T) {
				type outcome struct {
					err        string
					tick, hash uint64
				}
				var got [2]outcome
				for i := range got {
					s, err := session.New(sc.Seed, settings.Defaults("en"))
					if err != nil {
						t.Fatal(err)
					}
					p := autopilot.Pilot{Session: s, Step: s.Step}
					route := sc
					route.Steps = sc.Steps[:m.Step]
					if err := p.Run(route, false); err != nil {
						t.Fatal(err)
					}
					if i == 0 {
						if err := s.ApplyFault(hook); err != nil {
							t.Fatal(err)
						}
					} else {
						applyTestHook(t, s, hook)
					}
					route.Steps = sc.Steps[m.Step:]
					err = p.Run(route, false)
					var failure *autopilot.PredicateFailure
					if !errors.As(err, &failure) || failure.Name != m.Expect {
						t.Fatalf("want predicate %s, got %v", m.Expect, err)
					}
					got[i] = outcome{err.Error(), s.Tick(), s.Hash()}
					if err := s.Close(); err != nil {
						t.Fatal(err)
					}
				}
				if got[0] != got[1] {
					t.Fatalf("ApplyFault %+v, test hook %+v", got[0], got[1])
				}
			})
		}
	}
	if hooks < 11 {
		t.Fatalf("only %d simulation faults in the corpus", hooks)
	}
}

func TestApplyFaultErrors(t *testing.T) {
	s, err := session.New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	hash := s.Hash()
	for _, hook := range []string{"", "skip-interaction", "risers-41"} {
		if err := s.ApplyFault(hook); err == nil {
			t.Errorf("applied unknown fault %q", hook)
		}
	}
	if s.Hash() != hash {
		t.Fatal("a refused fault changed the session")
	}
	// The kerb is one entity: a second one is refused.
	if err := s.ApplyFault("ledge-on-walk"); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyFault("ledge-on-walk"); err == nil {
		t.Fatal("spawned the kerb twice")
	}
}

func applyTestHook(t *testing.T, s *session.Session, hook string) {
	t.Helper()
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
}

func parseScenario(t *testing.T, file string) autopilot.Scenario {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(file, err)
	}
	return sc
}
