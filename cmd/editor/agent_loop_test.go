//go:build agentapi

package main

import (
	"bytes"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/core/contracts/agent"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
)

// TestAgentLoopDepot is the M5 exit gate as one agent runs it against the
// live editor (§16.8): build room 7 with its lights in one batch in the
// human's open, empty scene, look at it, try a change in a workspace and merge it as one step, take that step
// back with history.undo, check that a Keeper can walk the aisle and save
// the check as a scenario.
//
// Two steps differ from §16.8. The room is built in the edit world,
// because workspace.merge lands changed fields but no new entities. And
// test.run plays the project's baked level, so walk120 walks the shipped
// depot, not the entities of this batch.
func TestAgentLoopDepot(t *testing.T) {
	h := startEditorOn(t, "depot.scene", []byte(`{"schema_version": 1, "entities": []}`))
	m := agenthost.StartBridge(t, agenthost.BuildBridge(t, t.TempDir()), h.socket, "depot", h.tokens)
	m.Send("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test-agent", "version": "0"}})

	const world, work = "edit:depot.scene", "ws:depot"
	data, err := os.ReadFile(filepath.Join("..", "..", "game", "rooms", "room7.batch.json"))
	if err != nil {
		t.Fatal(err)
	}
	var batch struct {
		World, Label string
		Commands     []map[string]any
	}
	if err := json.Unmarshal(data, &batch); err != nil || batch.World != "edit:depot" {
		t.Fatal(batch.World, err)
	}
	for i, c := range batch.Commands {
		c["entity"] = agenthost.UID(i + 1)
	}
	shell := len(batch.Commands)
	lamp := func(i int) string { return agenthost.UID(shell + 1 + i) }
	const lamps = 4
	for i := range lamps {
		batch.Commands = append(batch.Commands, map[string]any{"op": "spawn", "entity": lamp(i), "name": "depot lamp", "components": map[string]any{
			"world.transform": map[string]any{"position": [3]float32{10, -1.2, -50 - 4*float32(i)}},
			"gfx.light":       map[string]any{"color": [3]float32{1, .85, .6}, "intensity": 3, "range": 12},
		}})
	}

	// The guide and the schemas, then the room in one attributed batch.
	m.Call("help", "guide", nil, nil)
	m.Call("schema", "components", nil, nil)
	var br agent.BatchResult
	m.Call("cmd", "batch", map[string]any{"world": world, "label": batch.Label, "idempotency_key": "room7", "commands": batch.Commands}, &br)
	if !br.Applied || br.Spawned != shell+lamps {
		t.Fatalf("batch: %+v", br)
	}
	var tree agent.TreeResult
	m.Call("world", "tree", map[string]any{"world": world}, &tree)
	if tree.Total != shell+lamps {
		t.Fatalf("%d entities, want %d", tree.Total, shell+lamps)
	}
	eye, target := [3]float32{10, -1.6, -47.4}, [3]float32{10, -3.6, -60}
	var seen agent.DescribeResult
	m.Call("viewport", "describe", map[string]any{"world": world, "camera": map[string]any{"eye": eye, "target": target}, "width": 320, "height": 180}, &seen)
	if len(seen.Visible) < 20 {
		t.Errorf("%d entities in view down the aisle", len(seen.Visible))
	}
	lit := m.CaptureFrom(world, eye, target, 320, 180)

	// The lamps off in a workspace: the edit world does not change until
	// the merge, and history.undo takes the merge back.
	m.Call("workspace", "fork", map[string]any{"world": world, "workspace": work}, nil)
	var off []map[string]any
	for i := range lamps {
		off = append(off, map[string]any{"op": "set", "entity": lamp(i), "component": "gfx.light", "field": "intensity", "value": 0})
	}
	m.Call("cmd", "batch", map[string]any{"world": work, "label": "lamps off", "commands": off}, nil)
	if d := agenthost.Changed(lit, m.CaptureFrom(world, eye, target, 320, 180)); d != 0 {
		t.Errorf("a workspace edit changed %d pixels of the edit world", d)
	}
	var merged agent.MergeResult
	m.Call("workspace", "merge", map[string]any{"world": work, "label": "lamps off", "idempotency_key": "lamps-off", "discard": true}, &merged)
	if !merged.Applied || merged.Fields != lamps || len(merged.Conflicts) != 0 {
		t.Fatalf("merge: %+v", merged)
	}
	dark := m.CaptureFrom(world, eye, target, 320, 180)
	if a, b := meanLuma(lit), meanLuma(dark); a < b+5 {
		t.Errorf("the room is not lit by its lamps: luma %.1f with, %.1f without", a, b)
	} else {
		t.Logf("%d entities, %d in view, luma %.1f lit and %.1f dark", tree.Total, len(seen.Visible), a, b)
	}
	var undone agent.HistoryResult
	m.Call("history", "undo", map[string]any{"world": world, "revision": merged.Revision}, &undone)
	if undone.Reverted != 1 {
		t.Fatalf("undo: %+v", undone)
	}
	if d := agenthost.Changed(lit, m.CaptureFrom(world, eye, target, 320, 180)); d != 0 {
		t.Errorf("%d pixels differ after the undo", d)
	}

	// The walk, inline, then saved: test.save runs it with its mutation, a
	// bay moved into the aisle, and refuses a check that still passes.
	walk, err := os.ReadFile(filepath.Join("..", "..", "testdata", "scenarios", "refgame", "walk120.json"))
	if err != nil {
		t.Fatal(err)
	}
	var run struct {
		Results []struct {
			Passed bool
			Fault  *playtest.Fault
		}
	}
	m.Call("test", "run", map[string]any{"name": "walk120", "scenario": json.RawMessage(walk), "check_fault": true}, &run)
	if len(run.Results) != 1 || !run.Results[0].Passed || run.Results[0].Fault == nil || run.Results[0].Fault.Status != playtest.Detected {
		t.Fatalf("walk120: %+v", run.Results)
	}
	m.Call("test", "save", map[string]any{"name": "walk120", "scenario": json.RawMessage(walk)}, nil)
	saved, err := os.ReadFile(filepath.Join(h.root, "testdata", "scenarios", "refgame", "walk120.json"))
	var want bytes.Buffer
	if err == nil {
		err = json.Compact(&want, walk)
	}
	if err != nil || !bytes.Equal(saved, want.Bytes()) {
		t.Fatalf("saved %d bytes, want %d: %v", len(saved), want.Len(), err)
	}
}

func meanLuma(img *image.NRGBA) float64 {
	var sum float64
	for i := 0; i < len(img.Pix); i += 4 {
		sum += .299*float64(img.Pix[i]) + .587*float64(img.Pix[i+1]) + .114*float64(img.Pix[i+2])
	}
	return sum / float64(len(img.Pix)/4)
}
