package testscene

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	base "github.com/trogonengine/trogon/render/testscene"
	"github.com/trogonengine/waterworks/game/rooms"
)

func TestWaterworksExtendsEngineMeshes(t *testing.T) {
	shared, room := base.Assets(), WaterworksAssets()
	if len(shared) != int(ShapeBottle) || len(room) != len(shared)+3+len(rooms.YardAssets()) {
		t.Fatalf("engine and room mesh counts %d and %d, bottle index %d", len(shared), len(room), ShapeBottle)
	}
	for i, mesh := range shared {
		if !bytes.Equal(mesh, room[i]) {
			t.Fatalf("room replaced engine mesh %d", i)
		}
	}
	id, mesh, err := assets.DecodeMesh(room[ShapeBottle], assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if id.String() != "0193a000-0000-7000-8000-000000000004" || mesh.Name != "sample bottle" {
		t.Fatalf("unexpected bottle asset %v %q", id, mesh.Name)
	}
}

// The three shapes differ in silhouette but share the envelope a single
// box describes: radius 0.92, y from −1 to 1.
func TestBottleShapesShareEnvelope(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range BottleShapes() {
		m := BottleShapeMesh(s)
		var lo, hi [3]float32
		profile := ""
		for i := 0; i < len(m.Vertices); i += gfx.MeshVertexFloats {
			for a := range 3 {
				lo[a], hi[a] = min(lo[a], m.Vertices[i+a]), max(hi[a], m.Vertices[i+a])
			}
			profile += fmt.Sprintf("%.2f,%.2f;", m.Vertices[i], m.Vertices[i+1])
		}
		if lo != [3]float32{-.92, -1, -.92} || hi[1] != 1 || hi[0] < .919 || hi[2] < .91 {
			t.Errorf("%s spans %v to %v", m.Label, lo, hi)
		}
		if seen[profile] || len(m.Meshlets) == 0 {
			t.Errorf("%s repeats another silhouette or has no meshlets", m.Label)
		}
		seen[profile] = true
	}
}
