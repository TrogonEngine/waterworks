package main

import (
	"image"
	"math"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/ui"
)

func TestViewportInspectorMinimum(t *testing.T) {
	// At 1440 × 900 physical pixels and 150% scale the minimum logical
	// height leaves a 1056 × 660 overlay. A 20% inspector would be only
	// 211 pixels wide, so the 216-pixel minimum takes precedence.
	for _, tc := range []struct {
		left, right int
		want        image.Rectangle
	}{
		{2500, 2500, image.Rect(360, 172, 1080, 764)},
		{2750, 2250, image.Rect(395, 172, 1115, 764)},
		{3000, 2000, image.Rect(432, 172, 1145, 764)},
	} {
		layer, got := viewportLayout(ui.Dock{Left: tc.left, Right: tc.right}, 1440, 900, 1.5)
		if layer != image.Pt(1056, 660) || got != tc.want {
			t.Fatalf("split %d/%d: layer %v, panel %v, want %v", tc.left, tc.right, layer, got, tc.want)
		}
	}
}

func TestViewportLayout(t *testing.T) {
	e, _ := newTestEditor(t)
	for _, tc := range []struct {
		w, h  int
		scale float64
		panel image.Rectangle
	}{
		{1440, 900, 1, image.Rect(238, 126, 1182, 800)},
		{2160, 1350, 1.5, image.Rect(357, 189, 1773, 1200)},
	} {
		layer, r := viewportLayout(ui.Dock{}, tc.w, tc.h, tc.scale)
		if layer != image.Pt(1440, 900) || r != tc.panel {
			t.Fatal(layer, r)
		}
		for _, left := range []int{0, 2500} {
			e.dock.Left = left
			_, r := viewportLayout(e.dock, tc.w, tc.h, tc.scale)
			cx, cy, focal := e.projection()
			e.queuePick(cx, cy, false, false)
			if q := e.pendingPick; q.x != .5 || q.y != .5 || math.Abs(float64(focal)*tc.scale*2*math.Tan(fov/2)-float64(r.Dy())) > .001 {
				t.Fatal(r, q, focal)
			}
			if left != 0 && r.Min.X != tc.w/4 {
				t.Fatal("splitter", r)
			}
		}
	}
	for _, size := range []image.Point{{0, 0}, {800, 550}, {1367, 761}, {2011, 1481}} {
		layer, r := viewportLayout(e.dock, size.X, size.Y, 1.5)
		if size.X == 0 && !r.Empty() || size.X != 0 && (r.Empty() || !r.In(image.Rectangle{Max: size}) || layer.X < 960 || layer.Y < 660) {
			t.Fatal(size, layer, r)
		}
	}
}
