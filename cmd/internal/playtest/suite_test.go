package playtest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func testLevel(t *testing.T) *rooms.Bundle {
	t.Helper()
	level, err := rooms.Sources()
	if err != nil {
		t.Fatal(err)
	}
	return level
}

func writeScenario(t *testing.T, root, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(directory(root), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory(root), name+".json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSliceWithAndWithoutLastInteraction(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(directory("../../.."), "slice.json"))
	if err != nil {
		t.Fatal(err)
	}
	sc, err := autopilot.Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	altered, err := sc.Mutated()
	if err != nil {
		t.Fatal(err)
	}
	altered.Capture = true
	mutation, err := json.Marshal(altered)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeScenario(t, root, "normal", data)
	writeScenario(t, root, "skip", mutation)
	writeScenario(t, root, "whitespace", append(data, '\n'))
	level := testLevel(t)
	stock, cache := level.Stock, level.Cache
	var results []Case
	err = Run(t.Context(), root, level, []string{"normal", "skip", "whitespace", "normal"}, func(c Case) { results = append(results, c) })
	if err != nil || len(results) != 4 {
		t.Fatalf("results %+v, error %v", results, err)
	}
	good, bad, space := results[0], results[1], results[2]
	if level.Stock != stock || level.Cache != cache {
		t.Fatal("changed shared editor caches")
	}
	if good != results[3] || good.Failure != "" || good.Action != "Check pumps" || good.Step != len(sc.Steps) || good.Seed != sc.Seed || good.Tick == 0 || len(good.Hash) != 16 {
		t.Fatalf("baseline %+v", results)
	}
	if good.ScenarioHash != fmt.Sprintf("%x", sha256.Sum256(data)) || good.ScenarioHash == space.ScenarioHash || good.Hash != space.Hash {
		t.Fatalf("input and simulation hashes %+v", results)
	}
	if bad.Failure == "" || bad.Predicate != "pumps" || bad.Action != good.Action || bad.Step != good.Step || bad.Tick != good.Tick || bad.Hash == good.Hash || bad.ScenarioHash == good.ScenarioHash {
		t.Fatalf("fault %+v", bad)
	}
	// The headless route uses Pilot.Run directly. It must identify the
	// same failing instruction as the editor and CLI, including its tick.
	s, err := session.New(sc.Seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pilot := autopilot.Offline(s, s.Step)
	err = pilot.Run(altered, false)
	want := fmt.Sprintf("%s step %d at tick %d: ", sc.Name, bad.Step, bad.Tick)
	var failure *autopilot.PredicateFailure
	if !errors.As(err, &failure) || failure.Name != bad.Predicate || !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("route error %v, want %q for %s", err, want, bad.Predicate)
	}
	var decoded Case
	evidence := bad.Evidence()
	if len(evidence) > 600 || !strings.Contains(bad.Previous, "31. Wait 1 tick") || good.Previous != "" || strings.Contains(evidence, "Carrying") || json.Unmarshal([]byte(evidence), &decoded) != nil || decoded != bad {
		t.Fatalf("unscoped evidence %s", evidence)
	}
}

func TestInvalidFiles(t *testing.T) {
	root := t.TempDir()
	if _, err := Files(root); err == nil {
		t.Fatal("accepted missing corpus")
	}
	writeScenario(t, root, "truncated", []byte("{"))
	writeScenario(t, root, "malformed", []byte(`{"private-key":"secret"}`))
	writeScenario(t, root, "large", bytes.Repeat([]byte{' '}, 1<<20+1))
	if err := os.Mkdir(filepath.Join(directory(root), "subdir.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("truncated.json", filepath.Join(directory(root), "link.json")); err != nil {
		t.Log(err)
	}
	names, err := Files(root)
	if err != nil || !slices.Equal(names, []string{"large", "malformed", "truncated"}) {
		t.Fatalf("scenarios %v %v", names, err)
	}
	names = append(names, "link", "missing")
	count := 0
	err = Run(t.Context(), root, testLevel(t), names, func(c Case) {
		if c.Name != names[count] || c.Failure == "" || c.Hash != "" || c.Step != 0 || c.ScenarioHash != "" || strings.Contains(c.Evidence(), "private-key") {
			t.Errorf("bad input reported as %+v", c)
		}
		count++
	})
	if err != nil || count != len(names) {
		t.Fatalf("%d reports, %v", count, err)
	}
}

func TestCancellationAndInvalidRequests(t *testing.T) {
	root := t.TempDir()
	writeScenario(t, root, "empty", nil)
	level := testLevel(t)
	unexpected := func(c Case) { t.Fatalf("unexpected report %+v", c) }
	for _, name := range []string{"", "..", "a/b", `..\b`} {
		if err := Run(t.Context(), root, level, []string{"empty", name}, unexpected); err == nil {
			t.Fatal("invalid scenario accepted", name)
		}
	}
	names := []string{"empty", "empty"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	err := Run(ctx, root, level, names, func(c Case) { calls++; cancel() })
	if calls != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("calls %d err %v", calls, err)
	}
	if err := Run(ctx, root, level, names, unexpected); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled before run %v", err)
	}
}
