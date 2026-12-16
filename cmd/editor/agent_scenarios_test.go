//go:build agentapi

package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestAgentChecksBrokenLevel(t *testing.T) {
	root := t.TempDir()
	copyWindowProject(t, root)
	corpus := filepath.Join("testdata", "scenarios", "refgame")
	if err := os.MkdirAll(filepath.Join(root, corpus), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", corpus, "walk120.json"))
	if err != nil {
		t.Fatal(err)
	}
	old := agentFlags
	agentFlags = &agentHostFlags{farm: new(int)}
	t.Cleanup(func() { agentFlags = old })

	// The sidecar still identifies the room, but the room itself is missing
	// when the editor registers test.run and sim.farm.
	room := filepath.Join(root, "depot.scene")
	if err := os.Rename(room, room+".bak"); err != nil {
		t.Fatal(err)
	}
	e := &editor{root: root, file: "waterworks.scene"}
	scenarios, farm := e.agentScenarios(), e.agentFarm()
	if scenarios == nil || farm == nil {
		t.Fatal("missing editor checks")
	}
	if c, _, err := scenarios.Run(t.Context(), "walk120", data, false); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("test.run returned %+v, %v, want missing room error", c, err)
	}
	if ticks, err := farm.Ticks(t.Context(), "walk120", data); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("sim.farm estimated %d ticks, %v, want missing room error", ticks, err)
	}

	// Repairing the project should be enough, without restarting the editor.
	if err := os.Rename(room+".bak", room); err != nil {
		t.Fatal(err)
	}
	if c, _, err := scenarios.Run(t.Context(), "walk120", data, false); err != nil || c.Failure != "" {
		t.Errorf("test.run after repair: %+v, %v", c, err)
	}
	if ticks, err := farm.Ticks(t.Context(), "walk120", data); err != nil || ticks <= 0 {
		t.Errorf("sim.farm after repair: %d ticks, %v", ticks, err)
	}

	// Opening just the room still supports checks on the bundled level.
	e.file = "depot.scene"
	if ticks, err := e.agentFarm().Ticks(t.Context(), "walk120", data); err != nil || ticks <= 0 {
		t.Errorf("sim.farm on standalone scene: %d ticks, %v", ticks, err)
	}
}
