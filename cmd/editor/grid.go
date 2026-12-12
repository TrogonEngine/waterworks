package main

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/trogon/plugins/scenerender"
)

// The ground grid is drawn as flat quads in the billboard pass, so the
// scene's depth hides it under and behind geometry. It is an editor aid
// only: it never enters the document, picking or Play.
const (
	gridReach   = 24 // metres from the snapped focus to the faded edge
	gridSegment = 2  // metres per quad, so the fade follows distance
	gridHeight  = .002
	gridPixels  = 1.1 // apparent line width in logical pixels
)

var (
	gridMinor = mgl32.Vec4{.04, .054, .082, .9}
	gridMajor = mgl32.Vec4{.05, .066, .1, .95}
	gridX     = mgl32.Vec4{.62, .075, .085, .95}
	gridZ     = mgl32.Vec4{.07, .24, .78, .95}
)

func (e *editor) installGrid(a *core.App) error {
	return a.AddSystem(core.PostUpdate, core.System{Name: "editor.grid", After: []string{scenerender.SystemExtract, "roomview.presentation"}, Before: []string{render.SystemPublish}, WritesRes: core.Types(core.T[*gfx.Packets]()), Run: func(ctx *core.SystemCtx) {
		if e.play != nil || e.doc == nil {
			return
		}
		pk := ctx.MustResource[*gfx.Packets]()
		if !pk.Extract(ctx.Time()) || len(pk.Back().Views) == 0 {
			return
		}
		v := pk.Back().Views[0]
		eye := v.View.Inv().Col(3).Vec3()
		_, _, focal := e.projection()
		pk.Back().Billboards = appendGrid(pk.Back().Billboards, e.focus, eye, focal, v.Proj.Mul4(v.View))
	}})
}

// appendGrid adds lines every metre around focus, brighter every fifth
// and coloured on the X (red) and Z (blue) axes. Each segment's width is
// scaled by its distance from the eye so lines stay about one pixel wide.
// Segments outside the view are dropped: every quad sent is packed and
// depth-sorted with the scene's transparent surfaces each frame.
func appendGrid(out []gfx.Billboard, focus, eye vec, focal float32, clip mgl32.Mat4) []gfx.Billboard {
	if focal <= 0 {
		return out
	}
	planes := sidePlanes(clip)
	cx, cz := float32(math.Round(float64(focus[0]))), float32(math.Round(float64(focus[2])))
	fade := func(x, z float32) float32 {
		d := float32(math.Hypot(float64(x-focus[0]), float64(z-focus[2]))) / gridReach
		if d >= 1 {
			return 0
		}
		return (1 - d) * (1 - d)
	}
	for axis := range 2 {
		for i := -gridReach; i <= gridReach; i++ {
			line := float32(i)
			if axis == 0 {
				line += cz
			} else {
				line += cx
			}
			colour, scale := gridMinor, float32(1)
			switch {
			case line == 0 && axis == 0:
				colour, scale = gridX, 1.4
			case line == 0:
				colour, scale = gridZ, 1.4
			case int(line)%5 == 0:
				colour = gridMajor
			}
			for s := -gridReach; s < gridReach; s += gridSegment {
				along := float32(s) + gridSegment/2
				var mid, right, up vec
				if axis == 0 { // runs along X at z = line
					mid, right, up = vec{cx + along, gridHeight, line}, vec{1, 0, 0}, vec{0, 0, 1}
				} else {
					mid, right, up = vec{line, gridHeight, cz + along}, vec{0, 0, 1}, vec{1, 0, 0}
				}
				a := fade(mid[0], mid[2])
				if a <= 0.01 || !inside(planes, mid, gridSegment/2+.05) {
					continue
				}
				half := gridPixels * scale / 2 * max(.05, mid.Sub(eye).Len()) / focal
				c := colour
				c[3] *= a
				out = append(out, gfx.Billboard{Position: mid, Center: mid, Right: right, Up: up, HalfSize: mgl32.Vec2{gridSegment / 2, half}, Color: c})
			}
		}
	}
	return out
}

// sidePlanes are the left, right, bottom and top clip planes of a
// perspective clip matrix, normalised (Gribb and Hartmann). All four pass
// through the eye, so together they also reject points behind it; the
// near and far planes are left out because reverse-Z changes their form.
func sidePlanes(m mgl32.Mat4) [4]mgl32.Vec4 {
	r3 := m.Row(3)
	planes := [4]mgl32.Vec4{r3.Add(m.Row(0)), r3.Sub(m.Row(0)), r3.Add(m.Row(1)), r3.Sub(m.Row(1))}
	for i, p := range planes {
		if n := p.Vec3().Len(); n > 0 {
			planes[i] = p.Mul(1 / n)
		}
	}
	return planes
}

// inside reports whether a sphere touches the region the planes bound.
func inside(planes [4]mgl32.Vec4, c vec, radius float32) bool {
	for _, p := range planes {
		if p.Vec3().Dot(c)+p[3] < -radius {
			return false
		}
	}
	return true
}
