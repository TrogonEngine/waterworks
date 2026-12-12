// Package testscene extends the shared engine scene with the Waterworks
// bottle mesh. The engine uses the base scene independently of this game.
package testscene

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/contracts/gfx"
	base "github.com/trogonengine/trogon/testscene"
)

const ShapeBottle Shape = 3

func WaterworksAssets() [][]byte {
	return append(Assets(), assets.EncodeMesh(MeshGUID(ShapeBottle), base.MeshAsset(BottleMesh())))
}

// Revolve the closed silhouette. A hard normal at each ring keeps the
// shoulder and the cap visible when many samples share a single draw.
func BottleMesh() *gfx.MeshData {
	mesh := &gfx.MeshData{Label: "sample bottle"}
	profile := [][2]float32{{0, -1}, {.92, -1}, {.92, .32}, {.43, .6}, {.43, .8}, {.52, .8}, {.52, 1}, {0, 1}}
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
	return mesh
}
