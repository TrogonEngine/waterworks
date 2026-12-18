package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/waterworks/cmd/internal/playtest"
)

func TestCLISelectScenario(t *testing.T) {
	var out, diag bytes.Buffer
	err := run(t.Context(), "../..", []string{"-scenario", "slice"}, &out, &diag)
	if err != nil || diag.Len() != 0 {
		t.Fatalf("err %v, stderr %s", err, diag.String())
	}
	var c playtest.Case
	if json.Unmarshal(out.Bytes(), &c) != nil || out.String() != c.Evidence()+"\n" || c.Name != "slice" || c.Failure != "" || c.Step == 0 || len(c.ScenarioHash) != 64 || c.Hash == "" {
		t.Fatalf("output %s", out.String())
	}
}

func TestCLIFailedCasesContinue(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "testdata", "scenarios", "refgame")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"a": "{", "b": `{"schema_version":1,"name":"ok","capture":true,"seed":12,"world":"play","rooms":["waterworks","sluice","pumps"],"steps":[{"wait":1},{"assert":"unpowered"}]}`} {
		if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	err := run(t.Context(), root, nil, &out, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "1 of 2") {
		t.Fatalf("expected suite failure, got %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	var bad, ok playtest.Case
	if len(lines) != 2 || json.Unmarshal([]byte(lines[0]), &bad) != nil || json.Unmarshal([]byte(lines[1]), &ok) != nil || bad.Name != "a" || bad.Failure == "" || ok.Name != "b" || ok.Tick != 1 || ok.Failure != "" {
		t.Fatalf("stdout %s", out.String())
	}
	if err := run(t.Context(), root, nil, closedWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("expected write error, got %v", err)
	}
}

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestCLIUsageAndCancellation(t *testing.T) {
	for _, args := range [][]string{{"slice"}, {"-scenario", "../slice"}, {"-unknown"}} {
		var out bytes.Buffer
		if err := run(t.Context(), "../..", args, &out, io.Discard); err == nil || out.Len() != 0 {
			t.Fatalf("args %q: %v, output %s", args, err, out.String())
		}
	}
	var diag bytes.Buffer
	if err := run(t.Context(), "../..", []string{"-h"}, io.Discard, &diag); !errors.Is(err, flag.ErrHelp) || !strings.Contains(diag.String(), "-scenario") {
		t.Fatalf("help %v %s", err, diag.String())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run(ctx, "../..", nil, io.Discard, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled %v", err)
	}
}

func TestCheckFaults(t *testing.T) {
	var out bytes.Buffer
	if err := run(t.Context(), "../..", []string{"--check-faults", "--scenario", "gallery"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var record struct {
		playtest.Case
		Fault playtest.Fault `json:"fault"`
	}
	if err := json.Unmarshal(out.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record.Name != "gallery" || record.Failure != "" || record.Fault.Status != playtest.Detected || record.Fault.Predicate != "gallery" {
		t.Fatal(out.String())
	}
}

func TestCheckFaultsRejectsNoEvidence(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "testdata", "scenarios", "refgame")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, metadata, status, diagnostic string }{
		{"capture", `"capture":true`, "skipped", "no skip-interaction"},
		{"unnecessary", `"mutation":{"hook":"skip-interaction","step":0,"expect":"unpowered"}`, "failed", "1 of 1"},
	} {
		input := `{"schema_version":1,"world":"play","rooms":["waterworks","sluice","pumps"],"seed":42,"name":"spawn",` + tt.metadata + `,"steps":[{"interact":true},{"assert":"unpowered"}]}`
		path := filepath.Join(dir, tt.name+".json")
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := run(t.Context(), root, []string{"--scenario", tt.name, "--check-faults"}, &out, io.Discard)
		if err == nil || !strings.Contains(err.Error(), tt.diagnostic) || !strings.Contains(out.String(), `"status":"`+tt.status+`"`) || strings.Contains(out.String(), `"failure"`) {
			t.Errorf("record %s, err %v", out.String(), err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != input {
			t.Fatalf("changed input %v", err)
		}
	}
}

func TestFailureReportReproduces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "failure.json")
	var out, diag bytes.Buffer
	err := run(t.Context(), "../..", []string{"-scenario", "slice", "-fault", "-report", path}, &out, &diag)
	if err == nil || !strings.Contains(err.Error(), "1 of 1") || !strings.Contains(diag.String(), "failure.json") {
		t.Fatalf("expected a deliberate failure, got %v, stderr %s", err, diag.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r failureReport
	if json.Unmarshal(data, &r) != nil || !r.Fault || r.Backend != backend || r.Case.Name != "slice" || r.Case.Predicate != "pumps" ||
		r.Case.Failure == "" || r.Case.Tick == 0 || len(r.Case.ScenarioHash) != 64 || r.Build.Go == "" ||
		!strings.HasSuffix(r.Command, "-reproduce failure.json") || strings.Contains(string(data), dir) {
		t.Fatalf("report %s", data)
	}
	var c playtest.Case
	if json.Unmarshal(out.Bytes(), &c) != nil || c != r.Case {
		t.Fatalf("stdout %s, report %s", out.String(), data)
	}

	// A second tree with only the scenario replays the same failure.
	second := t.TempDir()
	corpus := filepath.Join(second, "testdata", "scenarios", "refgame")
	input, err := os.ReadFile("../../testdata/scenarios/refgame/slice.json")
	if err != nil || os.MkdirAll(corpus, 0o700) != nil || os.WriteFile(filepath.Join(corpus, "slice.json"), input, 0o600) != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(t.Context(), second, []string{"-reproduce", path}, &out, io.Discard); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	var same reproduction
	if json.Unmarshal(out.Bytes(), &same) != nil || !same.Reproduced || same.Case != r.Case || len(same.Differences) != 0 {
		t.Fatalf("reproduction %s", out.String())
	}

	// A changed input or measurement is named, never accepted.
	if err := os.WriteFile(filepath.Join(corpus, "slice.json"), append(input, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(t.Context(), second, []string{"-reproduce", path}, &out, io.Discard); err == nil || !strings.Contains(out.String(), "scenario_hash: report") {
		t.Fatalf("changed input: %v %s", err, out.String())
	}
	r.Case.Tick++
	r.Fault = false
	data, _ = json.Marshal(r)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(t.Context(), "../..", []string{"-reproduce", path}, &out, io.Discard); err == nil || !strings.Contains(out.String(), `"reproduced":false`) || !strings.Contains(out.String(), "tick: report") {
		t.Fatalf("passing replay: %v %s", err, out.String())
	}
}

func TestFailureReportUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none.json")
	var out bytes.Buffer
	if err := run(t.Context(), "../..", []string{"-scenario", "slice", "-report", path}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a passing run wrote a report")
	}
	if err := os.WriteFile(path, []byte(`{"backend":"headless simulation","case":{"name":"slice"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"-fault"}, {"-fault", "-scenario", "slice", "-check-faults"}, {"-fault", "-scenario", "slice", "-seeds", "1-2"},
		{"-reproduce", path}, {"-reproduce", path, "-scenario", "slice"}, {"-reproduce", filepath.Join(t.TempDir(), "missing.json")},
	} {
		out.Reset()
		if err := run(t.Context(), "../..", args, &out, io.Discard); err == nil || out.Len() != 0 {
			t.Fatalf("args %q: %v, output %s", args, err, out.String())
		}
	}
}

func TestCompareRoutes(t *testing.T) {
	const failing = "../../testdata/lab/slice-without-fuse.json"
	compare := func(path string) playtest.Comparison {
		t.Helper()
		var out bytes.Buffer
		if err := run(t.Context(), "../..", []string{"-scenario", "slice", "-compare", path}, &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		var r playtest.Comparison
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if len(r.Content) != 64 || len(r.Baseline.ScenarioHash) != 64 || r.Incomplete {
			t.Fatal(r)
		}
		return r
	}
	r := compare(failing)
	if r.First != 529 || r.Matched != 528 || r.Variant.Tick != 729 || r.Variant.Predicate != "pumps" || len(r.Window) != 7 ||
		r.Checkpoint == 0 || r.Checkpoint >= 529 || !r.Replayed || r.Control == nil || !r.Control.Matches ||
		r.Control.ChangedTick != 529 || r.Control.Passed != "pumps" || r.Control.Hash != r.Baseline.Hash {
		t.Fatalf("%+v", r)
	}
	d := r.Window[3]
	if d.Tick != 529 || d.ExpectedHash == d.ActualHash || len(d.Fields) != 2 || d.Fields[1] != (playtest.FieldChange{Name: "hall.carrying", Expected: true}) {
		t.Fatal(d)
	}
	same := compare("../../testdata/scenarios/refgame/slice.json")
	if same.First != 0 || same.Matched != 729 || same.Control != nil || len(same.Window) != 0 {
		t.Fatal(same)
	}
	for _, args := range [][]string{{"-compare", failing}, {"-scenario", "slice", "-compare", failing, "-fault"}, {"-scenario", "../slice", "-compare", failing}} {
		if err := run(t.Context(), "../..", args, io.Discard, io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
