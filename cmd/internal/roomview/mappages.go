package roomview

import (
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/virtualtexture"
	"github.com/trogonengine/waterworks/game/mapart"
)

const mapTile = 128
const mapSide = 8

type mapPages struct {
	cache   *virtualtexture.Cache
	binding *virtualtexture.Binding
	size    int
}

// The atlas takes just over 4 MiB. A complete 2048-square BC7 mip chain
// takes over 5 MiB. Keep the existing preflight conservative at all budgets.
// The great map is rectangular and the floor needs the page-table slot for ORM.
func pageable(l mapart.Layer, first uint32) bool {
	return l.Format == gfx.FormatBC7RGBAUnormSRGB && (l.Surface == mapart.Pumps || l.Surface == mapart.Valley) && l.Width>>first >= 2048
}

// Clip the local sheet to the camera before asking for tiles. Its UVs are
// linear in local XY, including along edges crossing the near plane.
func visibleMap(v gfx.View, model mgl32.Mat4, size int) image.Rectangle {
	clip := v.Proj.Mul4(v.View).Mul4(model)
	a := [12]mgl32.Vec2{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
	var b [12]mgl32.Vec2
	n := 4
	x, y, z, w := clip.Row(0), clip.Row(1), clip.Row(2), clip.Row(3)
	for _, plane := range [...]mgl32.Vec4{w.Add(x), w.Sub(x), w.Add(y), w.Sub(y), z, w.Sub(z)} {
		count := 0
		distance := func(p mgl32.Vec2) float32 { return plane[0]*p[0] + plane[1]*p[1] + plane[3] }
		prev := a[n-1]
		before := distance(prev)
		for _, p := range a[:n] {
			d := distance(p)
			if (d < 0) != (before < 0) {
				b[count] = prev.Add(p.Sub(prev).Mul(before / (before - d)))
				count++
			}
			if d >= 0 {
				b[count] = p
				count++
			}
			prev, before = p, d
		}
		if count < 3 {
			return image.Rectangle{}
		}
		a, n = b, count
	}
	bounds := image.Rectangle{Min: image.Pt(size, size)}
	for _, p := range a[:n] {
		u, v := float64(1+p[0])*float64(size)/2, float64(1-p[1])*float64(size)/2
		bounds.Min.X = min(bounds.Min.X, int(u))
		bounds.Min.Y = min(bounds.Min.Y, int(v))
		bounds.Max.X = max(bounds.Max.X, int(math.Ceil(u)))
		bounds.Max.Y = max(bounds.Max.Y, int(math.Ceil(v)))
	}
	return bounds.Intersect(image.Rect(0, 0, size, size))
}

func (p *mapPages) stream(views []gfx.View, model mgl32.Mat4) error {
	var region image.Rectangle
	for _, view := range views {
		region = region.Union(visibleMap(view, model, p.size))
	}
	if region.Empty() {
		return nil
	}
	// Update automatically coarsens wide views to fit the physical atlas.
	if _, err := p.cache.Update(region, 0, 4); err != nil {
		return err
	}
	return p.binding.Sync()
}
