package main

import (
	"image"
	"math"

	"github.com/trogonengine/trogon/core/contracts/ui"
)

// The overlay uses logical coordinates. Round each edge once in the
// framebuffer, including when the window is smaller than the minimum UI.
func viewportLayout(d ui.Dock, w, h int, scale float64) (layer image.Point, panel image.Rectangle) {
	if w <= 0 || h <= 0 {
		return
	}
	s := max(1/max(1, scale), 960/float64(w), 660/float64(h))
	layer = image.Pt(int(math.Round(float64(w)*s)), int(math.Round(float64(h)*s)))
	physical := func(pt image.Point) image.Point {
		return image.Pt((pt.X*w+layer.X/2)/layer.X, (pt.Y*h+layer.Y/2)/layer.Y)
	}
	r := d.Viewport(layer.X, layer.Y)
	return layer, image.Rectangle{Min: physical(r.Min), Max: physical(r.Max)}
}

func (e *editor) surfacePanel(w, h int) image.Rectangle {
	_, panel := viewportLayout(e.dock, w, h, e.win.ScaleFactor())
	return panel
}

// Camera projection and its inverse share the dock's centre and focal
// length. Pointer and overlay positions are both in logical layer pixels.
func (e *editor) projection() (cx, cy, focal float32) {
	r := e.dock.Viewport(e.width, e.height)
	return float32(r.Min.X+r.Max.X) / 2, float32(r.Min.Y+r.Max.Y) / 2, float32(r.Dy()) / (2 * float32(math.Tan(fov/2)))
}
