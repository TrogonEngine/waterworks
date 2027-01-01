//go:build agentapi

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
)

// agentFarm serves sim.farm in the editor (M5.5), for the same corpus and
// level as test.run: the level as saved on disk, or the one in the build
// for a scene outside a level. The workers are this binary again with
// -agent-farm-worker, kept between calls. It returns nil for a prefab.
func (e *editor) agentFarm() *agentapi.Farm {
	if filepath.Ext(e.file) != ".scene" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	root, err := filepath.Abs(e.root)
	if err != nil {
		return nil
	}
	workers := *agentFlags.farm
	if workers <= 0 {
		workers = max(1, runtime.NumCPU()/2) // the human is working here
	}
	p := playtest.NewProject(root, e.file)
	farm := playtest.Farm{Command: []string{exe, "-agent-farm-worker", "-project", root}, Workers: workers, Pool: &playtest.Pool{}}
	if _, err := p.Bundle(nil); errors.Is(err, rooms.ErrNotLevel) {
		// Choose the source here. A worker must never switch to the built-in
		// level if the project's files change between dispatch and startup.
		farm.Command = append(farm.Command, "-scene=")
		est := &playtest.TickEstimate{Host: playtest.NewHost(root, rooms.Sources)}
		return &agentapi.Farm{Dir: p.Dir, Run: farm.Run, Ticks: est.Ticks}
	}
	farm.Command = append(farm.Command, "-scene", e.file)
	f := &playtest.ProjectFarm{Project: p, Farm: farm}
	return &agentapi.Farm{Dir: p.Dir, Run: f.Run, Ticks: f.Ticks}
}

// serveAgentFarm runs this process as a farm worker if its flags ask for
// one. A worker opens no window.
func serveAgentFarm(root, file string) (bool, error) {
	if !*agentFlags.farmWorker {
		return false, nil
	}
	if file == "" {
		return true, playtest.ServeWorker(context.Background(), rooms.Sources, os.Stdin, os.Stdout)
	}
	return true, playtest.NewProject(root, file).ServeWorker(context.Background(), os.Stdin, os.Stdout)
}
