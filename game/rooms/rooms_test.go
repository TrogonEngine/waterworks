package rooms_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/assets"

	"github.com/trogonengine/trogon/assets/bake"
)

// TestRoom1Assets checks the room's batch against the project's asset
// root: it parses as cmd.batch parameters, and every mesh and material it
// names by GUID bakes to an asset of that kind. The agent-driven build
// and capture are in cmd/internal/integration (TestAgentReferenceRoom).
func TestRoom1Assets(t *testing.T) {
	var prm agent.BatchParams
	data, err := os.ReadFile("room1.batch.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &prm); err != nil {
		t.Fatal(err)
	}
	if prm.World != "edit:room1" || prm.IdempotencyKey == "" || len(prm.Commands) != 10 {
		t.Fatalf("batch: world %q, key %q, %d commands", prm.World, prm.IdempotencyKey, len(prm.Commands))
	}
	b, err := bake.Open(bake.Config{Root: "../../assets", CacheDir: t.TempDir(), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if p := b.Problems(); len(p) > 0 {
		t.Fatalf("asset root problems: %v", p)
	}
	ctx := context.Background()
	kindOf := func(g string) assets.Kind {
		t.Helper()
		guid, err := assets.ParseGUID(g)
		if err != nil {
			t.Fatal(err)
		}
		data, err := b.Open(ctx, guid)
		if err != nil {
			t.Fatalf("asset %s: %v", g, err)
		}
		_, a, err := assets.Decode(data, assets.DefaultLimits())
		if err != nil {
			t.Fatalf("asset %s: %v", g, err)
		}
		return a.Kind()
	}
	meshes := 0
	for _, c := range prm.Commands {
		mi, ok := c.Components["gfx.mesh_instance"]
		if !ok {
			continue
		}
		meshes++
		for field, want := range map[string]assets.Kind{"mesh": assets.KindMesh, "material": assets.KindMaterial} {
			var g string
			if err := json.Unmarshal(mi[field], &g); err != nil {
				t.Fatalf("%s: %s: %v", c.Name, field, err)
			}
			if got := kindOf(g); got != want {
				t.Errorf("%s: %s %s is a %s, want a %s", c.Name, field, g, got, want)
			}
		}
	}
	if meshes != 7 {
		t.Errorf("%d mesh instances, want 7", meshes)
	}
}
