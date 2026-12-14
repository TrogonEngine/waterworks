package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
)

// addFarmFlags runs one scenario over many seeds in worker processes
// (M5.5): -farm N -seeds 1-64 -scenario slice. A worker is this binary
// again with -farm-worker. The returned func reports whether the flags
// asked for a farm run or a worker, and runs it.
func addFarmFlags(flags *flag.FlagSet) func(ctx context.Context, root, name string, check bool, out io.Writer) (bool, error) {
	worker := flags.Bool("farm-worker", false, "internal: run as a farm worker process, serving jobs on stdin and stdout")
	workers := flags.Int("farm", 0, "with -seeds: the most worker processes (0: one per CPU)")
	seedList := flags.String("seeds", "", "run -scenario once per seed in worker processes: a list of seeds and ranges, as 1-64 or 3,7,10-12")
	return func(ctx context.Context, root, name string, check bool, out io.Writer) (bool, error) {
		switch {
		case *worker:
			return true, playtest.ServeWorker(ctx, rooms.Sources, os.Stdin, out)
		case *seedList == "" && *workers == 0:
			return false, nil
		case *seedList == "":
			return true, errors.New("-farm needs -seeds")
		case name == "":
			return true, errors.New("-seeds needs one -scenario")
		case check:
			return true, errors.New("-seeds runs without -check-faults, -fault, -baseline or -report")
		}
		seeds, err := parseSeeds(*seedList)
		if err != nil {
			return true, err
		}
		exe, err := os.Executable()
		if err != nil {
			return true, err
		}
		data, err := os.ReadFile(filepath.Join(root, "testdata", "scenarios", "refgame", name+".json"))
		if err != nil {
			return true, fmt.Errorf("cannot read scenario %q", name)
		}
		rep, err := playtest.Farm{Command: []string{exe, "-farm-worker"}, Workers: *workers}.Run(ctx, name, data, seeds, 0)
		if err != nil {
			return true, err
		}
		enc := json.NewEncoder(out)
		failed := 0
		for _, r := range rep.Results {
			if r.Case.Failure != "" {
				failed++
			}
			record := struct {
				playtest.Case
				Crashed bool `json:"crashed,omitempty"`
			}{r.Case, r.Crashed}
			if err := enc.Encode(record); err != nil {
				return true, err
			}
		}
		if failed > 0 {
			return true, fmt.Errorf("failed seeds: %d of %d", failed, len(seeds))
		}
		return true, nil
	}
}

// parseSeeds reads a comma-separated list of seeds and inclusive ranges.
func parseSeeds(s string) ([]uint64, error) {
	var seeds []uint64
	for part := range strings.SplitSeq(s, ",") {
		lo, hi, isRange := strings.Cut(strings.TrimSpace(part), "-")
		a, err := strconv.ParseUint(lo, 10, 64)
		b := a
		if err == nil && isRange {
			b, err = strconv.ParseUint(hi, 10, 64)
		}
		if err != nil || b < a {
			return nil, fmt.Errorf("invalid seeds %q", part)
		}
		if b-a >= playtest.DefaultMaxSeeds || len(seeds)+int(b-a)+1 > playtest.DefaultMaxSeeds {
			return nil, fmt.Errorf("more than %d seeds", playtest.DefaultMaxSeeds)
		}
		for v := a; ; v++ {
			seeds = append(seeds, v)
			if v == b {
				break
			}
		}
	}
	return seeds, nil
}
