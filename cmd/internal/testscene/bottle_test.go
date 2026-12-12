package testscene

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/contracts/assets"
	base "github.com/trogonengine/trogon/testscene"
)

func TestWaterworksExtendsEngineMeshes(t *testing.T) {
	shared, room := base.Assets(), WaterworksAssets()
	if len(shared) != int(ShapeBottle) || len(room) != len(shared)+1 {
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
