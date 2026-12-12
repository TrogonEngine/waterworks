package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/plugins/anim"
	"github.com/trogonengine/trogon/plugins/assets/bake"
)

func TestWaterworksCharacters(t *testing.T) {
	for _, tc := range []struct {
		name, socket  string
		joints, clips int
	}{{"keeper", "hand_r", 45, 18}, {"tender", "hand_l", 24, 8}} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join("characters", tc.name, tc.name+".glb")
			data, err := os.ReadFile(filepath.Join("../../assets", path))
			if err != nil {
				t.Fatal(err)
			}
			in := bake.NewImportContext(path, assets.MustParseGUID("844a4b4f-2298-4858-ac5a-97ffa182fd6b"), data, nil, assets.Limits{}, nil)
			if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
				t.Fatal(err)
			}
			if len(in.Warnings()) != 0 {
				t.Fatal(in.Warnings())
			}
			var m *assets.Model
			var mesh *assets.Mesh
			for _, o := range in.Outputs() {
				_, v, err := assets.Decode(o.Data, assets.DefaultLimits())
				if err != nil {
					t.Fatal(err)
				}
				switch raw := v.(type) {
				case *assets.Model:
					m = raw
				case *assets.Mesh:
					mesh = raw
				}
			}
			if m == nil || mesh == nil || len(m.Bindings) != 1 || len(m.Bindings[0].Joints) != tc.joints || len(m.Animations) != tc.clips || len(m.Bindings[0].Vertices) != int(mesh.VertexCount) {
				t.Fatal("incomplete character")
			}
			r, err := anim.FromModel(m, 0)
			if err != nil {
				t.Fatal(err)
			}
			id := -1
			for i, n := range m.Nodes {
				if n.Name == tc.socket {
					id = i
				}
			}
			if id < 0 {
				t.Fatal("missing socket")
			}
			model, skin := make([]mgl32.Mat4, len(r.Joints)), make([]mgl32.Mat4, len(r.Joints))
			for i, clip := range r.Clips {
				for k := 0; k <= int(clip.Duration); k++ {
					clock := anim.Clock{Started: true, Current: uint16(i), Time: uint64(k) * anim.One}
					r.Pose(clock, model, skin)
					if !r.Socket(clock, id).ApproxEqualThreshold(model[id], 1e-5) {
						t.Fatal(clip.Name, k)
					}
				}
			}
			t.Logf("%d vertices, %d joints, %d clips, socket %s", mesh.VertexCount, tc.joints, tc.clips, tc.socket)
		})
	}
}
