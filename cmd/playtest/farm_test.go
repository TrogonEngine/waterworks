package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/waterworks/cmd/internal/playtest"
)

// TestMain lets the farm tests run this test binary as their worker
// processes: the CLI runs itself again with -farm-worker.
func TestMain(m *testing.M) {
	if os.Getenv("PLAYTEST_FARM_WORKER") != "" {
		if err := run(context.Background(), ".", os.Args[1:], os.Stdout, os.Stderr); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCLIFarm(t *testing.T) {
	t.Setenv("PLAYTEST_FARM_WORKER", "1")
	var out, diag bytes.Buffer
	if err := run(t.Context(), "../..", []string{"-farm", "3", "-seeds", "1-4,9", "-scenario", "slice"}, &out, &diag); err != nil {
		t.Fatalf("%v, stderr %s", err, diag.String())
	}
	var seeds []uint64
	dec := json.NewDecoder(&out)
	for dec.More() {
		var c playtest.Case
		if err := dec.Decode(&c); err != nil {
			t.Fatal(err)
		}
		if c.Name != "slice" || c.Failure != "" || c.Hash == "" {
			t.Errorf("case %+v", c)
		}
		seeds = append(seeds, c.Seed)
	}
	if !slices.Equal(seeds, []uint64{1, 2, 3, 4, 9}) {
		t.Fatalf("seeds %v", seeds)
	}
	// An invalid scenario fails every seed, and the command.
	out.Reset()
	if err := run(t.Context(), "../..", []string{"-seeds", "1,2", "-scenario", "missing"}, &out, &diag); err == nil {
		t.Fatal("ran a missing scenario")
	}
}

func TestCLIFarmFlags(t *testing.T) {
	for _, args := range [][]string{
		{"-farm", "2", "-scenario", "slice"},
		{"-seeds", "1-3"},
		{"-seeds", "1-3", "-scenario", "slice", "-check-faults"},
		{"-seeds", "3-1", "-scenario", "slice"},
		{"-seeds", "x", "-scenario", "slice"},
		{"-seeds", "1-2000", "-scenario", "slice"},
	} {
		var out, diag bytes.Buffer
		if err := run(t.Context(), "../..", args, &out, &diag); err == nil || out.Len() != 0 {
			t.Errorf("%s: %v, output %q", strings.Join(args, " "), err, out.String())
		}
	}
	if s, err := parseSeeds("5, 7-9"); err != nil || !slices.Equal(s, []uint64{5, 7, 8, 9}) {
		t.Fatalf("seeds %v %v", s, err)
	}
	if s, err := parseSeeds("18446744073709551615"); err != nil || len(s) != 1 {
		t.Fatalf("largest seed %v %v", s, err)
	}
	if _, err := parseSeeds("0-1000,1001-1100"); err == nil {
		t.Fatal("past the cap over two ranges")
	}
}
