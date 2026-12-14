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

func TestFailureReportUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none.json")
	var out bytes.Buffer
	if err := run(t.Context(), "../..", []string{"-scenario", "slice", "-report", path}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a passing run wrote a report")
	}
	if err := os.WriteFile(path, []byte(`{"format":"trogon-playtest-regression","mismatch":{"name":"slice"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"-fault"}, {"-fault", "-scenario", "slice", "-check-faults"}, {"-fault", "-scenario", "slice", "-seeds", "1-2"},
		{"-baseline", "slice"}, {"-scenario", "slice", "-baseline", "missing"}, {"-scenario", "slice", "-baseline", "slice", "-seeds", "1-2"},
		{"-scenario", lab, "-baseline", lab}, {"-scenario", "slice", "-suggestion", path}, {"-include-conversation"},
		{"-scenario", "slice", "-report", path, "-suggestion", path}, {"-scenario", "missing.json"},
		{"-reproduce", path}, {"-reproduce", path, "-scenario", "slice"}, {"-reproduce", filepath.Join(t.TempDir(), "missing.json")},
	} {
		out.Reset()
		if err := run(t.Context(), "../..", args, &out, io.Discard); err == nil || out.Len() != 0 {
			t.Fatalf("args %q: %v, output %s", args, err, out.String())
		}
	}
}
