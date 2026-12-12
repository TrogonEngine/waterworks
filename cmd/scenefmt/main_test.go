package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/tools/scenefmt"
	"github.com/trogonengine/waterworks/game/components"
)

// TestGameComponents: with the game's types, a bad enum in a game
// component fails the check; the engine-only formatter keeps it opaque.
func TestGameComponents(t *testing.T) {
	scene := `{
  "schema_version": 1,
  "entities": [
    {
      "id": "6d1f0e7a-1c55-4f3e-9b8a-1f2a3b4c5d01",
      "components": {
        "game.door": {
          "state": STATE
        }
      }
    }
  ]
}
`
	dir := t.TempDir()
	check := func(state string, extra bool) (int, string) {
		name := filepath.Join(dir, "room.scene")
		if err := os.WriteFile(name, []byte(strings.Replace(scene, "STATE", state, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		types := components.Types()
		if !extra {
			types = nil
		}
		return scenefmt.Main([]string{"-check", name}, &out, &out, types...), out.String()
	}
	if code, out := check("2", true); code != 0 {
		t.Fatalf("valid door refused: %d %s", code, out)
	}
	if code, out := check("4", true); code != 1 || !strings.Contains(out, "enum") {
		t.Fatalf("out-of-range door state: %d %s", code, out)
	}
	if code, out := check("4", false); code != 0 {
		t.Fatalf("engine-only formatter should keep a game component opaque: %d %s", code, out)
	}
}
