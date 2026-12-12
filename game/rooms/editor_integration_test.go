package rooms_test

import (
	"os"
	"testing"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/merge"
	"github.com/trogonengine/trogon/plugins/assets/bake"
)

// The game owns the assertions about its authored models and rooms.
// Run them against the public editor APIs a separate project can use.
func TestProjectThumbnails(t *testing.T) {
	r, err := os.OpenRoot("../../assets")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	entries, err := browser.List(r)
	if err != nil {
		t.Fatal(err)
	}
	var meshes, mats int
	for _, i := range entries {
		switch i.Importer {
		case "gltf":
			meshes++
		case "material":
			mats++
		default:
			continue
		}
		im, err := browser.Thumbnail(t.Context(), r, i)
		if err != nil {
			t.Fatal(i.Path, err)
		}
		var covered int
		for j := 3; j < len(im.Pix); j += 4 {
			if im.Pix[j] != 0 {
				covered++
			}
		}
		if covered < 20 {
			t.Fatalf("%s only %d pixels", i.Path, covered)
		}
	}
	if meshes < 3 || mats < 3 {
		t.Fatal(meshes, mats)
	}
}

func TestReferenceKindsProject(t *testing.T) {
	root, err := os.OpenRoot("../../assets")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	index, err := browser.ReferenceKindsContext(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile("rooms/room1/block.gltf.meta")
	if err != nil {
		t.Fatal(err)
	}
	m, err := bake.ParseMeta(data)
	if err != nil {
		t.Fatal(err)
	}
	if index[m.GUID.UUID()] != "asset:model" || index[assets.DeriveGUID(m.GUID, assets.KindMesh, "mesh/0").UUID()] != "asset:mesh" || index[assets.DeriveGUID(m.GUID, assets.KindMaterial, "material/default").UUID()] != "asset:material" {
		t.Fatal("room 1 model or subassets missing")
	}
	t.Logf("%d reference kinds in project", len(index))
}

func TestRoomProjectReferences(t *testing.T) {
	root, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	lookup, err := merge.ProjectReferences(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"maps.scene.meta", "bottle.prefab.meta", "shelf.prefab.meta", "rack.prefab.meta"} {
		data, err := root.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		meta, err := bake.ParseMeta(data)
		if err != nil || !lookup(meta.GUID) {
			t.Fatal(name, err)
		}
	}
}
