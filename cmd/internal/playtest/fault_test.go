package playtest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
)

func TestAuthoredFaults(t *testing.T) {
	const root = "../../.."
	names, err := Files(root)
	if err != nil {
		t.Fatal(err)
	}
	// Pin the evidence expected by the reference game. Removing a mutation
	// must not quietly turn its route into a successful but untested capture.
	expected := map[string]string{
		"decoys": "rejected", "drop": "carrying", "fuse": "pumps", "gallery": "gallery",
		"maps": "valves-solved", "slice": "pumps", "store": "analysed",
	}
	seen := 0
	err = RunSuite(t.Context(), root, testLevel(t), names, true, func(c Case, f *Fault) {
		seen++
		if c.Failure != "" || f == nil {
			t.Fatalf("baseline %+v, fault %+v", c, f)
		}
		pred, required := expected[c.Name]
		if !required && f.Hook != "skip-interaction" {
			if f.Status != Skipped || f.Hash != "" || f.Predicate != "" || f.Detail == "" {
				t.Errorf("unexpected fault evidence for %s: %+v", c.Name, f)
			}
			return
		}
		if f.Status != Detected || f.Hook != "skip-interaction" || f.Predicate != f.Expected || f.Predicate == "" || (required && f.Predicate != pred) {
			t.Errorf("wrong fault for %s: %+v", c.Name, f)
		}
		if f.MutationStep <= 0 || f.Step <= f.MutationStep || f.Step > c.Step || f.Tick == 0 || len(f.Hash) != 16 || f.Hash == c.Hash {
			t.Errorf("invalid evidence: case %+v, fault %+v", c, f)
		}
		delete(expected, c.Name)
	})
	if err != nil || seen != len(names) || len(expected) != 0 {
		t.Fatalf("reports %d, missing routes %v, err %v", seen, expected, err)
	}
}

func TestFaultUsesDisposableInputs(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(directory("../../.."), "slice.json"))
	if err != nil {
		t.Fatal(err)
	}
	sc, err := autopilot.Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	before, err := json.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	level := testLevel(t)
	a := checkInteraction(t.Context(), level, sc)
	b := checkInteraction(t.Context(), level, sc)
	after, err := json.Marshal(sc)
	if err != nil || !bytes.Equal(before, after) || a.Status != Detected || *a != *b {
		t.Fatalf("changed inputs or diverged: %+v, %+v, %v", a, b, err)
	}
}

func TestWrongPredicateIsNotDetection(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(directory("../../.."), "fuse.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	// Both predicates are valid on this route. The missed interaction
	// breaks pumps first, so a request to prove hub-doors-open must fail.
	sc, err := autopilot.Parse(bytes.NewReader(data))
	if err != nil || sc.Mutation == nil {
		t.Fatalf("expected fuse mutation, got %v", err)
	}
	sc.Mutation.Expect = "hub-doors-open"
	data, err = json.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	writeScenario(t, root, "wrong", data)
	writeScenario(t, root, "bad", []byte("{"))
	seen := 0
	err = RunSuite(t.Context(), root, testLevel(t), []string{"bad", "wrong"}, true, func(c Case, f *Fault) {
		seen++
		if c.Name == "bad" {
			if c.Failure == "" || f.Status != Skipped || f.Hash != "" {
				t.Errorf("malformed baseline %+v %+v", c, f)
			}
			return
		}
		if c.Failure != "" || f.Status != Failed || f.Expected != "hub-doors-open" || f.Predicate != "pumps" {
			t.Errorf("incorrect diagnosis %+v %+v", c, f)
		}
	})
	if err != nil || seen != 2 {
		t.Fatalf("reports %d err %v", seen, err)
	}
}
