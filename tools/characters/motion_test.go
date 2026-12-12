package main

import (
	"encoding/binary"
	"encoding/json"
	"github.com/trogonengine/trogon/plugins/assets/bake"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/plugins/anim"
	"github.com/trogonengine/trogon/plugins/assets/bake/glbtest"
)

func animatedCube(t *testing.T, flat bool) []byte {
	t.Helper()
	glb := glbtest.Cube()
	n := binary.LittleEndian.Uint32(glb[12:])
	var d object
	if err := json.Unmarshal(glb[20:20+n], &d); err != nil {
		t.Fatal(err)
	}
	buf := glb[28+n:]
	at := func(d object, key string, i int) object { return d[key].([]any)[i].(object) }
	add := func(kind string, component, n int, data any) int {
		for len(buf)%4 != 0 {
			buf = append(buf, 0)
		}
		start := len(buf)
		var err error
		buf, err = binary.Append(buf, binary.LittleEndian, data)
		if err != nil {
			t.Fatal(err)
		}
		views := d["bufferViews"].([]any)
		d["bufferViews"] = append(views, map[string]any{"buffer": 0, "byteOffset": start, "byteLength": len(buf) - start})
		access := d["accessors"].([]any)
		d["accessors"] = append(access, map[string]any{"bufferView": len(views), "componentType": component, "count": n, "type": kind})
		return len(access)
	}
	attr := at(at(d, "meshes", 0), "primitives", 0)["attributes"].(map[string]any)
	if flat {
		delete(attr, "NORMAL")
	}
	var joints [glbtest.CubeVertices][4]uint8
	var weights [glbtest.CubeVertices][4]float32
	for i := range joints {
		joints[i][1] = 1
		weights[i] = [4]float32{.2, .4}
	}
	attr["JOINTS_0"] = add("VEC4", 5121, len(joints), joints)
	attr["WEIGHTS_0"] = add("VEC4", 5126, len(weights), weights)
	at(d, "nodes", 0)["children"] = []int{1, 2}
	at(d, "nodes", 1)["skin"] = 0
	d["nodes"] = append(d["nodes"].([]any), map[string]any{"name": "hand_r"})
	ib := add("MAT4", 5126, 2, []mgl32.Mat4{mgl32.Translate3D(0, -1, 0), mgl32.Translate3D(0, -1, 0)})
	d["skins"] = []any{map[string]any{"joints": []int{2, 0}, "inverseBindMatrices": ib}}
	times := add("SCALAR", 5126, 2, []float32{0, 2})
	values := add("VEC3", 5126, 6, [][3]float32{{}, {}, {0, 1, 0}, {0, -1, 0}, {1, 0, 0}, {}})
	d["animations"] = []any{map[string]any{"name": "lift", "samplers": []any{map[string]any{"input": times, "output": values, "interpolation": "CUBICSPLINE"}}, "channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 2, "path": "translation"}}}}}
	at(d, "buffers", 0)["byteLength"] = len(buf)
	js, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return glbtest.GLB(js, buf)
}

func TestGLTFSkinAndCubicAnimation(t *testing.T) {
	for _, flat := range []bool{false, true} {
		in := bake.NewImportContext("animated.glb", assets.MustParseGUID("89f12c07-3b70-4203-8e78-d4b365553694"), animatedCube(t, flat), nil, assets.Limits{}, nil)
		err := (bake.GLTFImporter{}).Import(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		if len(in.Warnings()) != 0 {
			t.Fatal(in.Warnings())
		}
		out := map[string]assets.Asset{}
		for _, o := range in.Outputs() {
			_, v, err := assets.Decode(o.Data, assets.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			out[o.Name] = v
		}
		m := out[""].(*assets.Model)
		mesh := out["mesh/0"].(*assets.Mesh)
		r, err := anim.FromModel(m, 0)
		if err != nil {
			t.Fatal(err)
		}
		b := &m.Bindings[0]
		if len(b.Vertices) != int(mesh.VertexCount) {
			t.Fatal("joint stream out of sync")
		}
		for _, v := range b.Vertices {
			if math.Abs(float64(v.Weights[0]+v.Weights[1])-1) > 1e-6 || math.Abs(float64(v.Weights[0])-1./3) > 1e-6 {
				t.Fatal(v)
			}
		}
		model, skin := make([]mgl32.Mat4, len(m.Nodes)), make([]mgl32.Mat4, len(m.Nodes))
		var palette [2]mgl32.Mat4
		var worst float64
		box := m.Animations[0].Bounds
		for k := 0; k <= 2400; k++ {
			u := float64(k) / 2400
			r.Pose(anim.Clock{Started: true, Time: uint64(math.Round(u * 120 * float64(anim.One)))}, model, skin)
			anim.GatherPalette(b, skin, palette[:])
			x, y := u*u*(3-2*u), 2*u*(1-u)
			worst = max(worst, math.Abs(float64(palette[0][12])-x), math.Abs(float64(palette[0][13])-y))
			for _, v := range b.Vertices {
				var p mgl32.Vec4
				for i, w := range v.Weights {
					p = p.Add(palette[v.Joints[i]].Mul4x1(mgl32.Vec4{glbtest.CubeHalf, glbtest.CubeHalf, glbtest.CubeHalf, 1}).Mul(w))
				}
				for j := range 3 {
					if !(box.Min[j] <= p[j] && p[j] <= box.Max[j]) {
						t.Fatal("pose outside clip bounds", k, p)
					}
				}
			}
		}
		if !(worst < 1e-4) {
			t.Fatal("spline error", worst)
		}
		t.Logf("flat=%t, vertices=%d, keys=%d, worst error %.8g", flat, len(b.Vertices), len(m.Animations[0].Channels[0].Keys), worst)
	}
}
