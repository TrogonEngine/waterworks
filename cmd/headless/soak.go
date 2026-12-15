package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"os/signal"

	"github.com/trogonengine/waterworks/cmd/internal/soak"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// addSoakFlags runs refgame.soak (§13 M7.1): a scenario looped in one
// world, two worlds per seed. One JSON line per seed, then the totals.
func addSoakFlags(fs *flag.FlagSet) func() (bool, error) {
	path := fs.String("soak", "", "loop a Waterworks JSON scenario headless and check hashes, heap and goroutines")
	seeds := fs.Int("soak-seeds", 16, "seeds a -soak runs, two worlds each")
	loops := fs.Int("soak-loops", 3, "least times each world of a -soak plays the scenario")
	ticks := fs.Uint64("soak-ticks", 10000, "least ticks each world of a -soak runs")
	return func() (bool, error) {
		if *path == "" {
			return false, nil
		}
		if *seeds < 1 {
			return true, errors.New("-soak-seeds must be at least 1")
		}
		f, err := os.Open(*path)
		if err != nil {
			return true, err
		}
		defer f.Close()
		sc, err := autopilot.Parse(f)
		if err != nil {
			return true, err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		enc := json.NewEncoder(os.Stdout)
		r, err := soak.Run(ctx, sc, soak.Options{
			Seeds: soak.Seeds(*seeds), Loops: *loops, MinTicks: *ticks,
			Report: func(s soak.Seed) { _ = enc.Encode(s) },
		})
		r.Seeds = nil
		return true, errors.Join(err, enc.Encode(r))
	}
}
