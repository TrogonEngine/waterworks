package main

import (
	"flag"
	"os"

	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
)

// addScenarioFlags serves the agent host's test.run and test.save over
// the scenario corpus of a project root, when the corpus is there (M5.4).
func addScenarioFlags(fs *flag.FlagSet) func(*headless.Options) {
	root := fs.String("scenario-root", ".", "project root whose testdata/scenarios/refgame the agent API's test.run and test.save use")
	return func(o *headless.Options) {
		h := playtest.NewHost(*root, rooms.Sources)
		if info, err := os.Stat(h.Dir); err != nil || !info.IsDir() {
			return
		}
		o.ScenarioDir, o.RunScenario = h.Dir, h.Run
	}
}
