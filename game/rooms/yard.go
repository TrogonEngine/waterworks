package rooms

import (
	"encoding/binary"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// # Room 8: the reservoir yard
//
// The yard lies south of the entry hall, outdoors: x -20..20, z 4..44.
// Its ground is one sculpted mesh, a height field that rolls by up to a
// metre, flattens to the hall's floor at the threshold and around the
// basin, and carries 0.35 m humps across the perimeter walk. The basin is
// cut into it at x 8..20, z 10..34, 3 m deep; the sluice wheel stands on
// its west rim. The south gate is where a new game starts.
const (
	YardMinX, YardMaxX = -20, 20
	YardMinZ, YardMaxZ = 4, 44
	// YardStep is the ground mesh's grid spacing.
	YardStep = .5
	// Basin rectangle and floor.
	BasinMinX, BasinMaxX = 8, 20
	BasinMinZ, BasinMaxZ = 10, 34
	BasinFloor           = -3
	// BumpHeight is the height of the humps on the perimeter walk.
	BumpHeight = .35
	bumpRadius = 1.2
)

// YardGroundGUID names the ground mesh, served to physics as a mesh
// collider and to the renderer as the ground.
const YardGroundGUID = "6b0d8c52-62e4-5d3f-9d52-0c3f4e1a8a10"

// YardRockGUID names the rock mesh and its chain of levels of detail.
const YardRockGUID = "8e9f3a71-1c4b-5e2d-a6f0-7b2d4c9e1f33"

// PerimeterWalk is the loop the perimeter scenario walks, from the gate.
func PerimeterWalk() [8][2]float32 {
	return [8][2]float32{{0, 41}, {-17, 41}, {-17, 7}, {5.5, 7}, {5.5, 38}, {17, 38}, {17, 41}, {0, 41}}
}

// YardBumpCount is the number of humps across the perimeter walk.
const YardBumpCount = 6

// YardBumps are the humps across the perimeter walk.
func YardBumps() [YardBumpCount][2]float32 {
	return [YardBumpCount][2]float32{{-9, 41}, {-17, 30}, {-17, 16}, {-6, 7}, {5.5, 20}, {11, 38}}
}

func smooth(e0, e1, x float32) float32 {
	t := min(max((x-e0)/(e1-e0), 0), 1)
	return t * t * (3 - 2*t)
}

// rectDistance is the distance from (x, z) to the rectangle.
func rectDistance(x, z, x0, z0, x1, z1 float32) float32 {
	dx := max(x0-x, 0, x-x1)
	dz := max(z0-z, 0, z-z1)
	return float32(math.Hypot(float64(dx), float64(dz)))
}

// InBasin reports whether (x, z) lies in the basin.
func InBasin(x, z float32) bool {
	return x > BasinMinX && x < BasinMaxX && z > BasinMinZ && z < BasinMaxZ
}

// YardHeight is the ground's height at (x, z), the basin excluded.
func YardHeight(x, z float32) float32 {
	roll := .55*float32(math.Sin(float64(.21*x+.4)))*float32(math.Cos(float64(.17*z))) +
		.35*float32(math.Sin(float64(.13*z+.11*x+1.3)))
	// Flat where the hall's floor meets the yard, along the paths and
	// around the basin's rim.
	roll *= smooth(0, 4, rectDistance(x, z, -5, YardMinZ, 5, 8))
	roll *= smooth(0, 3, rectDistance(x, z, BasinMinX-1.5, BasinMinZ-1.5, BasinMaxX, BasinMaxZ+1.5))
	h := roll
	for _, b := range YardBumps() {
		r := float32(math.Hypot(float64(x-b[0]), float64(z-b[1])))
		if r < bumpRadius {
			h += BumpHeight * (1 + float32(math.Cos(float64(math.Pi*r/bumpRadius)))) / 2
		}
	}
	return h
}

// YardGround returns the height at (x, z), the basin floor inside it.
func YardGround(x, z float32) float32 {
	if InBasin(x, z) {
		return BasinFloor
	}
	return YardHeight(x, z)
}

// YardGroundMesh is the ground: a grid every YardStep over the yard, in
// world coordinates, with the basin cut 3 m deep.
func YardGroundMesh() *gfx.MeshData {
	nx := int((YardMaxX-YardMinX)/YardStep) + 1
	nz := int((YardMaxZ-YardMinZ)/YardStep) + 1
	m := &gfx.MeshData{Label: "yard ground"}
	at := func(i, j int) (float32, float32, float32) {
		x, z := YardMinX+float32(i)*YardStep, YardMinZ+float32(j)*YardStep
		return x, YardGround(x, z), z
	}
	for j := range nz {
		for i := range nx {
			x, y, z := at(i, j)
			_, l, _ := at(max(i-1, 0), j)
			_, r, _ := at(min(i+1, nx-1), j)
			_, d, _ := at(i, max(j-1, 0))
			_, u, _ := at(i, min(j+1, nz-1))
			n := mgl32.Vec3{l - r, 2 * YardStep, d - u}.Normalize()
			m.Vertices = append(m.Vertices, x, y, z, n[0], n[1], n[2])
		}
	}
	for j := range nz - 1 {
		for i := range nx - 1 {
			a := uint32(j*nx + i)
			b, c, d := a+1, a+uint32(nx), a+uint32(nx)+1
			// Counter-clockwise seen from above (+Y).
			m.Indices = append(m.Indices, a, c, b, b, c, d)
		}
	}
	return m
}

// Rock is one boulder: its centre on the ground, scale and turn.
type Rock struct {
	Pos   mgl32.Vec3
	Scale mgl32.Vec3
	Yaw   float32
}

// YardRocks are the yard's 20 boulders, clear of the paths.
func YardRocks() [20]Rock {
	spots := [20][3]float32{
		{-14, 11, 1.3}, {-11.5, 13, .7}, {-13, 20, 1.1}, {-10.5, 24, .8}, {-14, 27, 1.2},
		{-11, 34, .9}, {-14, 36.5, 1}, {-7, 33, .6}, {-4, 28, 1.1}, {-7.5, 21, .9},
		{-3.5, 17, .7}, {-8, 13, 1}, {-2, 34, .8}, {-9.5, 37.5, .6}, {1.5, 26, .9},
		{-5, 11, .55}, {9, 36.5, .7}, {14, 36.2, .6}, {-18.6, 22, .8}, {-15, 39, .7},
	}
	var out [20]Rock
	for i, s := range spots {
		w := s[2]
		h := w * .7
		out[i] = Rock{Pos: mgl32.Vec3{s[0], YardHeight(s[0], s[1]) + h*.4, s[1]}, Scale: mgl32.Vec3{w, h, w * 1.15}, Yaw: float32(i) * 1.37}
	}
	return out
}

// rockRadius is the rock's radius in object units, inside a unit cube.
func rockRadius(theta, phi float64) float64 {
	return .42 + .05*math.Sin(2*theta+.7)*math.Cos(3*phi) + .035*math.Cos(3*theta)*math.Sin(2*phi+1.1)
}

// YardRockMesh is a boulder of 48 rings and 96 segments with two coarser
// levels that skip every other and every fourth ring and segment. Each
// level's error is the most a skipped vertex strays from the surface
// the level draws.
func YardRockMesh() *gfx.MeshData {
	const rings, segs = 48, 96
	m := &gfx.MeshData{Label: "rock"}
	pos := func(i, j int) mgl32.Vec3 {
		theta := math.Pi * float64(i) / rings
		phi := 2 * math.Pi * float64(j%segs) / segs
		r := rockRadius(theta, phi)
		st, ct := math.Sincos(theta)
		sp, cp := math.Sincos(phi)
		return mgl32.Vec3{float32(r * st * cp), float32(r * ct), float32(r * st * sp)}
	}
	idx := func(i, j int) uint32 { return uint32(i*(segs+1) + j) }
	for i := range rings + 1 {
		for j := range segs + 1 {
			p := pos(i, j)
			// Central differences give the normal.
			a := pos(min(i+1, rings), j).Sub(pos(max(i-1, 0), j))
			b := pos(i, j+1).Sub(pos(i, j+segs-1))
			n := b.Cross(a)
			if n.Len() < 1e-6 {
				n = p
			}
			n = n.Normalize()
			if n.Dot(p) < 0 {
				n = n.Mul(-1)
			}
			m.Vertices = append(m.Vertices, p[0], p[1], p[2], n[0], n[1], n[2])
		}
	}
	level := func(step int) []uint32 {
		var out []uint32
		for i := 0; i < rings; i += step {
			for j := 0; j < segs; j += step {
				a, b, c, d := idx(i, j), idx(i, j+step), idx(i+step, j), idx(i+step, j+step)
				if i > 0 {
					out = append(out, a, b, c)
				}
				if i+step < rings {
					out = append(out, b, d, c)
				}
			}
		}
		return out
	}
	m.Indices = level(1)
	for _, step := range []int{2, 4} {
		var worst float32
		for i := range rings {
			for j := range segs {
				i0, j0 := i/step*step, j/step*step
				u, v := float32(i-i0)/float32(step), float32(j-j0)/float32(step)
				// The level's quad, split as the triangles split it.
				p00, p01, p10, p11 := pos(i0, j0), pos(i0, j0+step), pos(i0+step, j0), pos(i0+step, j0+step)
				var q mgl32.Vec3
				if u+v <= 1 {
					q = p00.Add(p10.Sub(p00).Mul(u)).Add(p01.Sub(p00).Mul(v))
				} else {
					q = p11.Add(p01.Sub(p11).Mul(1 - u)).Add(p10.Sub(p11).Mul(1 - v))
				}
				worst = max(worst, pos(i, j).Sub(q).Len())
			}
		}
		m.LODs = append(m.LODs, gfx.MeshLOD{Indices: level(step), Error: worst})
	}
	return m
}

// WheelPosition is the sluice wheel's hub on the basin's west rim.
func WheelPosition() mgl32.Vec3 { return mgl32.Vec3{7.55, 1.15, 22} }

// WheelStand is where the Keeper turns the wheel.
func WheelStand() mgl32.Vec3 { return mgl32.Vec3{6.45, 0, 22} }

// GateStart is where a new game starts, inside the south gate.
func GateStart() mgl32.Vec3 { return mgl32.Vec3{0, 0, 42.4} }

// YardLamps are the six lamp posts.
func YardLamps() [6][2]float32 {
	return [6][2]float32{{-12, 9}, {-12, 31}, {3, 13}, {3, 31}, {-6, 40}, {12, 39.5}}
}

// YardAssets returns the yard's baked meshes: the ground and the rock with
// its levels of detail.
func YardAssets() [][]byte {
	return [][]byte{
		assets.EncodeMesh(assets.GUID(uuid.MustParse(YardGroundGUID)), meshAsset(YardGroundMesh())),
		assets.EncodeMesh(assets.GUID(uuid.MustParse(YardRockGUID)), meshAsset(YardRockMesh())),
	}
}

// meshAsset converts a position-and-normal mesh, its levels included, to
// a mesh asset with one submesh and 32-bit indices.
func meshAsset(m *gfx.MeshData) *assets.Mesh {
	n := len(m.Vertices) / gfx.MeshVertexFloats
	a := &assets.Mesh{Name: m.Label, Layout: assets.AttrPosition | assets.AttrNormal, VertexCount: uint32(n), IndexFormat: assets.Index32}
	b := assets.AABB{Min: [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32},
		Max: [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}}
	for i, f := range m.Vertices {
		a.Vertices = binary.LittleEndian.AppendUint32(a.Vertices, math.Float32bits(f))
		if c := i % gfx.MeshVertexFloats; c < 3 {
			b.Min[c], b.Max[c] = min(b.Min[c], f), max(b.Max[c], f)
		}
	}
	indices := func(src []uint32) []byte {
		out := make([]byte, 0, 4*len(src))
		for _, i := range src {
			out = binary.LittleEndian.AppendUint32(out, i)
		}
		return out
	}
	a.Indices = indices(m.Indices)
	for _, l := range m.LODs {
		a.LODs = append(a.LODs, assets.MeshLOD{Indices: indices(l.Indices), Error: l.Error})
	}
	a.Submeshes = []assets.Submesh{{IndexCount: uint32(len(m.Indices)), Bounds: b}}
	a.Materials = []assets.GUID{{}}
	a.Bounds = b
	return a
}
