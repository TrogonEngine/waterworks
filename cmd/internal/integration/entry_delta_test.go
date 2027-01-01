//go:build agentapi

package integration_test

import (
	"encoding/json"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// TestAgentEntryDelta applies the additive M3 request over the shipped M2
// batch through the real bridge. The original M2 capture is a separate gate.
func TestAgentEntryDelta(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" || raceDetector {
		t.Skip("needs local Unix sockets and software rendering without -race")
	}
	headless, bridge := buildRoomBinaries(t, t.TempDir())
	assets := bakeProjectAssets(t)
	backends := []string{string(gfx.BackendSoftware)}
	for b := range strings.SplitSeq(os.Getenv("GOD3_GOLDEN_BACKENDS"), ",") {
		if b = strings.TrimSpace(b); b != "" && !slices.Contains(backends, b) {
			backends = append(backends, b)
		}
	}
	for _, backend := range backends {
		t.Run(backend, func(t *testing.T) {
			host := startRoomHost(t, headless, backend, assets)
			checkEntryDelta(t, startRoomBridge(t, bridge, host))
		})
	}
}

func checkEntryDelta(t *testing.T, a *roomAgent) {
	const room = "edit:room1"
	a.send("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "entry-builder", "version": "0"}})
	a.call("world", "create", map[string]any{"world": room}, nil)
	apply := func(path string, rev uint64, spawns int) {
		t.Helper()
		data, err := os.ReadFile("../../../game/rooms/" + path)
		if err != nil {
			t.Fatal(err)
		}
		var batch agent.BatchParams
		if err := json.Unmarshal(data, &batch); err != nil {
			t.Fatal(err)
		}
		if batch.World != room || batch.IdempotencyKey == "" {
			t.Fatalf("bad batch header in %s", path)
		}
		for _, c := range batch.Commands {
			if c.Op != agent.OpSpawn && !(c.Op == agent.OpAdd && c.Component == "physics.collider") {
				t.Fatalf("non-additive command %+v", c)
			}
		}
		var first, retry agent.BatchResult
		a.call("cmd", "batch", json.RawMessage(data), &first)
		a.call("cmd", "batch", json.RawMessage(data), &retry)
		if !first.Applied || first.Revision != rev || first.Spawned != spawns || !retry.Replayed || retry.Batch != first.Batch {
			t.Fatalf("%s initial %+v retry %+v", path, first, retry)
		}
	}
	read := func(n int) map[string]agent.Entity {
		t.Helper()
		var tree agent.TreeResult
		a.call("world", "tree", map[string]any{"world": room, "limit": 30,
			"components": []string{"world.transform", "gfx.mesh_instance", "gfx.light", "gfx.sun", "physics.collider"}}, &tree)
		byName := map[string]agent.Entity{}
		for _, e := range tree.Entities {
			byName[e.Name.Text] = e
		}
		if tree.Truncated || tree.Total != n || len(byName) != n {
			t.Fatalf("got %d entities with %d names, want %d", tree.Total, len(byName), n)
		}
		return byName
	}
	apply("room1.batch.json", 1, 10)
	before := read(10)
	apply("room1.m3.batch.json", 2, 9)
	after := read(19)
	check := func(name, component, field, want string) {
		t.Helper()
		got := after[name].Values[component][field]
		if !sameJSONNumbers(json.RawMessage(want), got) {
			t.Errorf("%s %s.%s = %s, want %s", name, component, field, got, want)
		}
	}
	for name, orig := range before {
		now := after[name]
		if now.ID != orig.ID || now.Parent != orig.Parent {
			t.Errorf("%s identity or parent changed", name)
		}
		for k, fields := range orig.Values {
			if !reflect.DeepEqual(now.Values[k], fields) {
				t.Errorf("%s changed %s", name, k)
			}
		}
		// Half a unit per axis, scaled by the unchanged mesh transform.
		if orig.Values["gfx.mesh_instance"] != nil {
			check(name, "physics.collider", "shape", "0")
			check(name, "physics.collider", "motion", "0")
			check(name, "physics.collider", "layer", "1")
			check(name, "physics.collider", "half_extents", "[0.5,0.5,0.5]")
		}
	}
	for name, e := range after {
		if _, existed := before[name]; existed {
			continue
		}
		parent := before["room1"].ID
		if name == "lamp hum" {
			parent = before["lamp"].ID
		}
		if e.Parent != parent {
			t.Errorf("%s parent %s, want %s", name, e.Parent, parent)
		}
	}
	const tr, col = "world.transform", "physics.collider"
	sim, err := session.New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	check("keeper spawn", tr, "position", string(raw(sim.Position())))
	check("keeper spawn", tr, "rotation", "[0,0,0,1]")
	check("door north", tr, "position", string(raw(sim.DoorPosition())))
	check("door north", tr, "scale", "[2,2.2,0.1]")
	check("door north", col, "motion", "1")
	check("door north", col, "half_extents", "[0.5,0.5,0.5]")
	if !slices.ContainsFunc(sim.Blocks(), func(b session.Block) bool {
		return b.IsDoor() && after["door north"].ID == b.ID
	}) {
		t.Errorf("missing gameplay door %s", after["door north"].ID)
	}
	check("trigger plate", tr, "position", "[0,0.75,-2.9]")
	check("trigger plate", col, "half_extents", "[1,0.75,0.8]")
	check("trigger plate", col, "trigger", "true")
	check("trigger plate", col, "layer", "8")
	check("trigger plate", col, "mask", "2")
	check("breaker lever", tr, "position", "[3.95,1.2,-1]")
	check("breaker lever", tr, "scale", "[0.18,0.64,0.44]")
	check("breaker lever", col, "layer", "4")
	check("south boundary", tr, "position", "[0,1,4.08]")
	check("south boundary", col, "layer", "16")
	check("wall lamp east", tr, "position", "[3.8,2.4,-2.5]")
	check("wall lamp west", tr, "position", "[-3.8,2.4,-2.5]")
	for _, lamp := range []string{"wall lamp west", "wall lamp east"} {
		check(lamp, "gfx.light", "type", "0")
		check(lamp, "gfx.light", "color", "[1,0.58,0.24]")
		check(lamp, "gfx.light", "intensity", "0")
		check(lamp, "gfx.light", "range", "4")
	}
	check("entry probe", tr, "position", "[0,1.5,0]")
	check("entry probe", tr, "scale", "[8,3,8]")
	check("lamp hum", tr, "position", "[0,0,0]")
	entry, err := rooms.EntryLighting()
	if err != nil {
		t.Fatal(err)
	}
	if entry.Probe.BoxMin != [3]float32{-4, 0, -4} || entry.Probe.BoxMax != [3]float32{4, 3, 4} {
		t.Errorf("probe bounds %+v", entry.Probe)
	}
	check("lamp", tr, "position", string(raw(entry.Hum)))
	img, _ := captureRoom(t, a, room)
	x, y := roomProjector(t)(sim.DoorPosition())
	c := patch(img, x, y)
	t.Logf("room 1 M3 entities=%d door centre %v", len(after), c)
	if c.g < 40 || c.g < 1.2*c.r || c.g < 1.1*c.b {
		t.Errorf("expected green enamel over open doorway at %d,%d, got %v", x, y, c)
	}
}
