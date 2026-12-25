package testscene

import (
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	base "github.com/trogonengine/trogon/render/testscene"
)

// Keep one shape namespace for rooms containing both generic primitives
// and Waterworks props. The engine owns the IDs of the first three shapes.
type Shape = base.Shape

const (
	ShapeCube   = base.ShapeCube
	ShapeSphere = base.ShapeSphere
	ShapeFloor  = base.ShapeFloor
)

func MeshGUID(s Shape) assets.GUID                 { return base.MeshGUID(s) }
func EntityID(i int) uuid.UUID                     { return base.EntityID(i) }
func CubeMesh() *gfx.MeshData                      { return base.CubeMesh() }
func SphereMesh(rings, segments int) *gfx.MeshData { return base.SphereMesh(rings, segments) }
func Assets() [][]byte                             { return base.Assets() }
func Placements() []base.Placement                 { return base.Placements() }
func Spawn(s world.Store) error                    { return base.Spawn(s) }
func View(w, h uint32) gfx.View                    { return base.View(w, h) }
func Sun() gfx.DirectionalLight                    { return base.Sun() }
func Upload(r gfx.Renderer) (base.Meshes, error)   { return base.Upload(r) }
func AppendInstances(dst []gfx.Instance, m base.Meshes) []gfx.Instance {
	return base.AppendInstances(dst, m)
}
