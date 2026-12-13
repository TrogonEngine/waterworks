package playtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
)

func corpusScenario(t *testing.T, name string) autopilot.Scenario {
	t.Helper()
	f, err := os.Open(filepath.Join(directory("../../.."), name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil || sc.Mutation == nil {
		t.Fatalf("expected a %s mutation, got %v", name, err)
	}
	return sc
}

// A simulation fault applied after the wheel has turned cannot break the
// later "wheel" assertion: the route passes and the fault is not detected.
func TestLateSimulationFaultIsNotDetection(t *testing.T) {
	sc := corpusScenario(t, "finale")
	if sc.Mutation.Hook != "seized-wheel" || sc.Steps[3].Assert != "wheel" {
		t.Fatalf("finale changed: %+v", sc.Mutation)
	}
	sc.Mutation.Step = 3
	f := checkInteraction(t.Context(), testLevel(t), sc)
	if f.Status != Failed || f.Detail != "route still passed under the fault" || f.Step != len(sc.Steps) || f.Predicate != "" || f.MutationStep != 4 {
		t.Fatalf("late fault: %+v", f)
	}
}

// A hook the session does not know stops the route before the step it
// was meant to precede.
func TestUnknownSimulationFaultFails(t *testing.T) {
	sc := corpusScenario(t, "patrol")
	m := *sc.Mutation
	m.Hook = "bogus"
	sc.Mutation = &m
	f := checkInteraction(t.Context(), testLevel(t), sc)
	if f.Status != Failed || f.Step != 1 || !strings.Contains(f.Detail, "unknown fault") || len(f.Hash) != 16 {
		t.Fatalf("unknown fault: %+v", f)
	}
}

// A skip-interaction mutation that does not target an interaction is
// refused before any simulation runs.
func TestInvalidInputMutationFails(t *testing.T) {
	sc := corpusScenario(t, "patrol")
	sc.Mutation = &autopilot.Mutation{Hook: "skip-interaction", Step: 0, Expect: "patrol-laps"}
	f := checkInteraction(t.Context(), testLevel(t), sc)
	if f.Status != Failed || f.Detail != "cannot prepare input mutation" || f.Step != 0 || f.Hash != "" {
		t.Fatalf("invalid input mutation: %+v", f)
	}
}
