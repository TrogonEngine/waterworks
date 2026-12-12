package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Keep the M3 snapshots reproducible without tying later M4a edits of
// published scenes to what the greybox generator can express.
func TestGeneratedSubScenes(t *testing.T) {
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, tc := range []struct {
		room, scene     string
		meshes, markers int
	}{
		{"room2", "sluice.scene", 50, 0},
		{"room3", "pumps.scene", 57, 9},
	} {
		t.Run(tc.scene, func(t *testing.T) {
			dir := "../../rooms"
			name := tc.room + ".batch.json"
			batch := read(filepath.Join(dir, name))
			output := filepath.Join("generated", tc.room+".scene")
			want := read(filepath.Join(dir, output))
			var generated []byte
			if tc.room == "room3" {
				generated = read(filepath.Join(dir, "hub_gen.go"))
			}
			meta := tc.scene + ".meta"
			sidecar := read(filepath.Join(dir, meta))
			edited := []byte("editor revision")
			t.Chdir(t.TempDir())
			for name, data := range map[string][]byte{name: batch, tc.scene: edited, meta: sidecar} {
				if err := os.WriteFile(name, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := generate(); err != nil {
					t.Fatal(err)
				}
				got := read(output)
				if !bytes.Equal(got, want) || bytes.Count(got, []byte(`"id":`)) != tc.meshes+tc.markers || bytes.Count(got, []byte(`"gfx.mesh_instance":`)) != tc.meshes {
					t.Fatalf("snapshot drift in %s, run go generate ./game/...", output)
				}
				if generated != nil && !bytes.Equal(read("hub_gen.go"), generated) {
					t.Fatal("hub marker drift, run go generate ./game/rooms")
				}
				if !bytes.Equal(read(tc.scene), edited) || !bytes.Equal(read(meta), sidecar) {
					t.Fatal("generation overwrote editor changes or asset identity")
				}
			}
		})
	}
}
