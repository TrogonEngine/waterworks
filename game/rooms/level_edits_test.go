package rooms

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

func TestResolveDistinguishesStandaloneScene(t *testing.T) {
	if _, err := Resolve([]byte(`{"entities":[]}`), files); !errors.Is(err, ErrNotLevel) {
		t.Fatalf("standalone scene: %v, want ErrNotLevel", err)
	}
	for _, scene := range []string{
		`{"entities":[{"components":{"waterworks.level":null}}]}`,
		`{"entities":[{"components":{"waterworks.level":{}}}]}`,
		`{"entities":[{"components":{"waterworks.level":{"rooms":[]}}}]}`,
		`{"entities":[{"components":{"waterworks.level":{"rooms":false}}}]}`,
		`{"entities":[`,
	} {
		if _, err := Resolve([]byte(scene), files); err == nil || errors.Is(err, ErrNotLevel) {
			t.Errorf("invalid level %s: got %v, want validation error", scene, err)
		}
	}
}

// TestResolveEditsReplacesScene: an edit named after a room scene stands
// in for that file (an agent's workspace run before it merges), and the
// other rooms still come from the source.
func TestResolveEditsReplacesScene(t *testing.T) {
	plain, err := Sources()
	if err != nil {
		t.Fatal(err)
	}
	depot := []byte(`{"schema_version":1,"entities":[]}`)
	b, err := ResolveEdits(Level(), files, map[string][]byte{"depot.scene": depot})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.Index(b.RoomFiles, "depot.scene")
	if i < 0 || !slices.Equal(b.RoomFiles, plain.RoomFiles) {
		t.Fatalf("rooms %v, want %v with depot.scene", b.RoomFiles, plain.RoomFiles)
	}
	for j := range b.Scenes {
		want := plain.Scenes[j]
		if j == i+1 { // Scenes[0] is the level
			want = depot
		}
		if !bytes.Equal(b.Scenes[j], want) {
			t.Errorf("scene %d differs", j)
		}
	}
}
