package playtest

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/waterworks/game/rooms"
)

// copyProject writes the level's scene files to root/game/rooms.
func copyProject(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, "game", "rooms")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	err := fs.WalkDir(rooms.SourceFiles(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(rooms.SourceFiles(), path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, path), data, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "waterworks.scene"), rooms.Level(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// moveEntityX moves the named entity of a scene along x.
func moveEntityX(t *testing.T, scene []byte, name string, dx float32) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(scene, &doc); err != nil {
		t.Fatal(err)
	}
	for _, raw := range doc["entities"].([]any) {
		c := raw.(map[string]any)["components"].(map[string]any)
		if n, _ := c["world.name"].(map[string]any); n == nil || n["text"] != name {
			continue
		}
		p := c["world.transform"].(map[string]any)["position"].([]any)
		p[0] = p[0].(float64) + float64(dx)
		out, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	t.Fatalf("no entity %q", name)
	return nil
}

// TestProjectRunFiles: the project host reads the level from disk and
// runs a scenario with a room's file replaced, as an agent's workspace
// is run before it merges. walk120 passes on the project's depot and
// fails once the replacement depot has a bay row in the aisle, the
// scenario's own mutation built into the room.
func TestProjectRunFiles(t *testing.T) {
	root := t.TempDir()
	copyProject(t, root)
	p := NewProject(root, filepath.Join("game", "rooms", "waterworks.scene"))
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "scenarios", "refgame", "walk120.json"))
	if err != nil {
		t.Fatal(err)
	}
	c, f, err := p.Run(t.Context(), "walk120", data, true)
	if err != nil || c.Failure != "" || f == nil || f.Status != Detected {
		t.Fatalf("project run: %+v %+v %v", c, f, err)
	}
	depot, err := os.ReadFile(filepath.Join(root, "game", "rooms", "depot.scene"))
	if err != nil {
		t.Fatal(err)
	}
	same, _, err := p.RunFiles(t.Context(), "walk120", data, false, map[string][]byte{"depot.scene": depot})
	if err != nil || same != c {
		t.Fatalf("the same depot as a file: %+v, want %+v (%v)", same, c, err)
	}
	blocked := moveEntityX(t, depot, "bay row 0 east back", -4)
	bad, _, err := p.RunFiles(t.Context(), "walk120", data, false, map[string][]byte{"depot.scene": blocked})
	if err != nil || bad.Failure == "" {
		t.Fatalf("a bay row in the aisle: %+v %v", bad, err)
	}
	t.Logf("depot: %s at tick %d; bay row in the aisle: %s", c.ScenarioHash, c.Tick, bad.Failure)
}
