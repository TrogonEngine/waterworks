package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A module with a sound target, one behind a tag, and one that fails.
func TestRun(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the fuzzer")
	}
	root := t.TempDir()
	write(t, root, map[string]string{
		"go.mod":        "module example.test/m\n\ngo 1.27\n",
		"a/a_test.go":   "package a\n\nimport \"testing\"\n\nfunc FuzzGood(f *testing.F) { f.Add(1); f.Fuzz(func(*testing.T, int) {}) }\nfunc FuzzyHelper(int) {}\n",
		"b/dev_test.go": "//go:build dev\n\npackage b_test\n\nimport \"testing\"\n\nfunc FuzzDev(f *testing.F) { f.Add(1); f.Fuzz(func(*testing.T, int) {}) }\n",
		"b/b.go":        "package b\n",
	})
	var out strings.Builder
	if err := run(t.Context(), root, []string{"-time", "10x"}, &out); err == nil {
		t.Error("accepted a count for a time")
	}
	if err := run(t.Context(), root, []string{"-time", "100ms"}, &out); err != nil || strings.Count(out.String(), "ok ") != 2 || strings.Count(out.String(), "execs: ") != 2 {
		t.Fatal(err, out.String())
	}
	write(t, root, map[string]string{"c/c_test.go": "package c\n\nimport \"testing\"\n\nfunc FuzzBad(f *testing.F) { f.Add(1); f.Fuzz(func(t *testing.T, n int) { t.Fatal(n) }) }\n"})
	out.Reset()
	err := run(t.Context(), root, []string{"-time", "100ms"}, &out)
	if err == nil || !strings.Contains(err.Error(), "1 of 3 targets failed: example.test/m/c.FuzzBad") || strings.Count(out.String(), "ok ") != 2 {
		t.Fatal(err, out.String())
	}
	write(t, root, map[string]string{"d/d_test.go": "//go:build ios\n\npackage d\n\nimport \"testing\"\n\nfunc FuzzLost(f *testing.F) {}\n"})
	if _, err := discover(t.Context(), root); err == nil || !strings.Contains(err.Error(), "no tag set builds FuzzLost") {
		t.Error(err)
	}
}

// What players share or copy into place must stay fuzzed (§15.18).
func TestTargets(t *testing.T) {
	targets, err := discover(t.Context(), "../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"FuzzLoc", "FuzzMappings", "FuzzReplay", "FuzzSaveLoad", "FuzzSettings"} {
		if !slices.ContainsFunc(targets, func(t target) bool { return t.name == want }) {
			t.Errorf("missing %s in %v", want, targets)
		}
	}
}
