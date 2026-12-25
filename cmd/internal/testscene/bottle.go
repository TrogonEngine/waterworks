// Package testscene extends the shared engine scene with the Waterworks
// bottle mesh. The engine uses the base scene independently of this game.
package testscene

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/assets/bake/meshopt"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	base "github.com/trogonengine/trogon/render/testscene"
	"github.com/trogonengine/waterworks/game/rooms"
)

// The store's three bottle shapes. They share one envelope, a cylinder of
// radius 0.92 from y −1 to 1, so a single unit box bounds every bottle
// and only the silhouettes differ.
const (
	ShapeBottle Shape = 3 // straight body, sloped shoulder, narrow neck
	ShapeFlask  Shape = 4 // round belly, long thin neck
	ShapeJar    Shape = 5 // wide body, short wide mouth and lid
)

// BottleShapes lists the store's bottle shapes in order.
func BottleShapes() [3]Shape { return [3]Shape{ShapeBottle, ShapeFlask, ShapeJar} }

func WaterworksAssets() [][]byte {
	out := Assets()
	for _, s := range BottleShapes() {
		out = append(out, assets.EncodeMesh(MeshGUID(s), base.MeshAsset(BottleShapeMesh(s))))
	}
	return append(out, rooms.YardAssets()...)
}

// BottleMesh is the sample bottle, [ShapeBottle].
func BottleMesh() *gfx.MeshData { return BottleShapeMesh(ShapeBottle) }

// BottleShapeMesh revolves the closed silhouette of one bottle shape. A
// hard normal at each ring keeps the shoulder and the cap visible when
// many samples share a single draw. Meshlets let the renderer cull the
// 9,000 store bottles behind the racks and the far side of each bottle
// (decision 0018).
func BottleShapeMesh(s Shape) *gfx.MeshData {
	var mesh *gfx.MeshData
	var profile [][2]float32
	switch s {
	case ShapeFlask:
		mesh = &gfx.MeshData{Label: "flask"}
		profile = [][2]float32{{0, -1}, {.62, -1}, {.92, -.7}, {.92, -.1}, {.62, .3}, {.26, .45}, {.26, .86}, {.34, .86}, {.34, 1}, {0, 1}}
	case ShapeJar:
		mesh = &gfx.MeshData{Label: "jar"}
		profile = [][2]float32{{0, -1}, {.92, -1}, {.92, .55}, {.74, .68}, {.74, .76}, {.86, .76}, {.86, 1}, {0, 1}}
	default:
		mesh = &gfx.MeshData{Label: "sample bottle"}
		profile = [][2]float32{{0, -1}, {.92, -1}, {.92, .32}, {.43, .6}, {.43, .8}, {.52, .8}, {.52, 1}, {0, 1}}
	}
	const sides = 8
	for i, a := range profile[:len(profile)-1] {
		z := profile[i+1]
		for j := range sides {
			vertex := func(k int, p [2]float32) uint32 {
				sn, cs := math.Sincos(2 * math.Pi * float64(k) / sides)
				x, y := float32(cs), float32(sn)
				n := mgl32.Vec3{x * (z[1] - a[1]), a[0] - z[0], y * (z[1] - a[1])}.Normalize()
				index := uint32(len(mesh.Vertices) / gfx.MeshVertexFloats)
				mesh.Vertices = append(mesh.Vertices, x*p[0], p[1], y*p[0], n[0], n[1], n[2])
				return index
			}
			lo, hi, nextLo, nextHi := vertex(j, a), vertex(j, z), vertex(j+1, a), vertex(j+1, z)
			if a[0] != 0 {
				mesh.Indices = append(mesh.Indices, lo, hi, nextLo)
			}
			if z[0] != 0 {
				mesh.Indices = append(mesh.Indices, hi, nextHi, nextLo)
			}
		}
	}
	idx, ml := meshopt.BuildMeshlets(mesh.Vertices, gfx.MeshVertexFloats, mesh.Indices, 64, 124)
	mesh.Indices = idx
	for _, c := range ml {
		mesh.Meshlets = append(mesh.Meshlets, gfx.Meshlet{FirstIndex: c.FirstIndex, IndexCount: c.IndexCount, Center: c.Center,
			Radius: c.Radius, ConeAxis: c.ConeAxis, ConeCutoff: c.ConeCutoff, ConeApex: c.ConeApex})
	}
	return mesh
}
