package playtest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestProjectFarmWorkerProcess is not a test: it is the worker process of
// TestProjectFarm.
func TestProjectFarmWorkerProcess(t *testing.T) {
	root := os.Getenv("FARM_PROJECT")
	if root == "" {
		t.Skip("the project farm test's worker process")
	}
	if NewProject(root, "game/rooms/waterworks.scene").ServeWorker(context.Background(), os.Stdin, os.Stdout) != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// TestProjectFarm: a run plays the level on disk. Workers stay between
// runs, but not past a saved room, and none plays a level the run did not
// start with.
func TestProjectFarm(t *testing.T) {
	root := t.TempDir()
	copyProject(t, root)
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "scenarios", "refgame", "walk120.json"))
	if err != nil {
		t.Fatal(err)
	}
	pool := &Pool{}
	t.Cleanup(func() { _ = pool.Close() })
	f := &ProjectFarm{Project: NewProject(root, "game/rooms/waterworks.scene"), Farm: Farm{
		Command: []string{os.Args[0], "-test.run=^TestProjectFarmWorkerProcess$"}, Env: []string{"FARM_PROJECT=" + root}, Workers: 2, Pool: pool}}
	run := func(started int, pass bool) {
		t.Helper()
		rep, err := f.Run(t.Context(), "walk120", data, []uint64{1, 2}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Started != started || len(rep.Results) != 2 {
			t.Errorf("started %d workers, want %d; %d results", rep.Started, started, len(rep.Results))
		}
		n, err := f.Ticks(t.Context(), "walk120", data)
		if err != nil || n <= 0 {
			t.Errorf("%d ticks, %v", n, err)
		}
		for _, r := range rep.Results {
			if r.Crashed || (r.Case.Failure == "") != pass {
				t.Errorf("want pass %v: %+v", pass, r)
			}
		}
	}
	run(2, true)
	run(0, true)
	path := filepath.Join(root, "game", "rooms", "depot.scene")
	depot, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, moveEntityX(t, depot, "bay row 0 east back", -4), 0o600); err != nil {
		t.Fatal(err)
	}
	run(2, false)

	// A room saved between the start of the run and of its worker.
	stale := f.Farm
	stale.Env = append(stale.Env, levelEnv+"=00")
	if _, err := stale.Run(t.Context(), "walk120", data, []uint64{1}, 0); err == nil || !strings.Contains(err.Error(), "run it again") {
		t.Errorf("a worker on another level: %v", err)
	}
}
