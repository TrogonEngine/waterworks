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

// TestMergeRoomEdits merges two writers of the gallery room with the
// game's component types. Edits to different entities merge to the same
// bytes from either side. Two values for one field keep ours in the scene
// and theirs, with the base, in the conflict file.
func TestMergeRoomEdits(t *testing.T) {
	data, err := os.ReadFile("../../game/rooms/gallery.scene")
	if err != nil {
		t.Fatal(err)
	}
	base := string(data)
	edit := func(old, text string) string {
		t.Helper()
		if strings.Count(base, `"text": "`+old+`"`) != 1 {
			t.Fatalf("expected one entity named %q", old)
		}
		return strings.Replace(base, `"text": "`+old+`"`, `"text": "`+text+`"`, 1)
	}
	merge := func(ours, theirs string) (int, string, string) {
		t.Helper()
		dir := t.TempDir()
		t.Chdir(dir)
		for name, s := range map[string]string{"base": base, "gallery.scene": ours, "theirs": theirs} {
			if err := os.WriteFile(name, []byte(s), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var out bytes.Buffer
		code := scenefmt.Main([]string{"-merge", "base", "gallery.scene", "theirs", "-path", "gallery.scene"}, &out, &out, components.Types()...)
		got, err := os.ReadFile("gallery.scene")
		if err != nil {
			t.Fatal(err)
		}
		return code, string(got), out.String()
	}

	slate, ceiling := edit("slate", "slate board"), edit("gallery ceiling", "gallery vault")
	code, merged, out := merge(slate, ceiling)
	if code != 0 || !strings.Contains(merged, `"slate board"`) || !strings.Contains(merged, `"gallery vault"`) {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if code, reverse, out := merge(ceiling, slate); code != 0 || reverse != merged {
		t.Fatalf("the merge depends on the side, exit %d:\n%s", code, out)
	}

	chalk := edit("slate", "chalk board")
	code, kept, out := merge(slate, chalk)
	if code != 1 || kept != slate || !strings.Contains(out, `different values (base "slate", ours "slate board", theirs "chalk board")`) {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	side, err := os.ReadFile("gallery.scene.conflict.json")
	if err != nil || !bytes.Contains(side, []byte(`"text":"chalk board"`)) || !bytes.Contains(side, []byte(`/components/world.name/text","reason":"different values"`)) {
		t.Fatalf("conflict file %v:\n%s", err, side)
	}
}
