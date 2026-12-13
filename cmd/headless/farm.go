package main

import (
	"context"
	"flag"
	"os"

	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
)

// addFarmFlags gives the agent host's sim.farm its workers (M5.5,
// blueprint §4.7): this binary again, with -farm-worker, one process per
// world, kept between calls. sim.farm charges each seed the ticks the
// scenario runs in this process (playtest.TickEstimate). The returned
// func reports whether this process is a worker.
func addFarmFlags(fs *flag.FlagSet) func(*headless.Options) bool {
	worker := fs.Bool("farm-worker", false, "internal: run as a sim.farm worker process, serving jobs on stdin and stdout")
	workers := fs.Int("farm", 0, "most worker processes of the agent API's sim.farm (0: one per CPU)")
	return func(o *headless.Options) bool {
		if *worker {
			return true
		}
		if exe, err := os.Executable(); err == nil {
			// Workers stay between calls for playtest.DefaultIdle. The
			// host keeps the pool until it exits; then the idle workers
			// read the end of their stdin and exit too.
			o.RunFarm = playtest.Farm{Command: []string{exe, "-farm-worker"}, Workers: *workers, Pool: &playtest.Pool{}}.Run
			o.FarmTicks = (&playtest.TickEstimate{Host: playtest.NewHost("", rooms.Sources)}).Ticks
		}
		return false
	}
}

// serveFarmWorker loads the level and serves farm jobs until stdin ends.
func serveFarmWorker() error {
	return playtest.ServeWorker(context.Background(), rooms.Sources, os.Stdin, os.Stdout)
}
