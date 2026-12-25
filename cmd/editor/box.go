package main

import (
	"fmt"
	"image"
	"math"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
)

type selectionBox struct {
	start  image.Point
	bounds image.Rectangle
	add    bool
}

func selectable(st world.Store, r entry) bool {
	if r.hidden {
		return false
	}
	entity, ok := st.Lookup(r.id)
	if !ok {
		return false
	}
	info, _ := st.Get(entity, world.EditorInfoComponentID).(*world.EditorInfo)
	return info == nil || !info.Locked && !info.Hidden
}

func (e *editor) boxPointer(kind core.InputKind, x, y int) {
	if e.box == nil || len(e.rows) == 0 {
		e.box = nil
		return
	}
	box := e.box
	box.bounds = image.Rect(box.start.X, box.start.Y, x, y).Intersect(e.dock.Viewport(e.width, e.height))
	e.layer = nil
	if kind != core.InputRelease {
		return
	}
	e.box = nil
	if box.bounds.Dx() < 3 || box.bounds.Dy() < 3 {
		if math.Abs(float64(x-box.start.X)) < 3 && math.Abs(float64(y-box.start.Y)) < 3 {
			if e.win != nil {
				e.queuePick(float32(x), float32(y), box.add, true)
				return
			}
			old := e.selected
			if e.pick(float32(x), float32(y)) {
				i := e.selected
				e.selected = old
				e.selectRow(i, box.add, true)
				e.refresh()
			}
		}
		return
	}
	e.selectBox(box.bounds, box.add)
}

// Marquee selection uses authored pivots, including non-mesh objects.
// Scan in hierarchy order for a stable primary. Commit the IDs together
// so a cancelled drag never disturbs the previous selection.
func (e *editor) selectBox(bounds image.Rectangle, add bool) {
	if len(e.rows) == 0 {
		return
	}
	st, _ := world.StoreOf(e.doc.World())
	view, _ := world.StoreOf(e.view)
	cam := view.Get(e.camera, world.TransformComponentID).(*world.Transform)
	inv := cam.Rotation.Conjugate()
	cx, cy, focal := e.projection()
	primary := -1
	extra := map[uuid.UUID]bool{}
	for i, row := range e.rows {
		if !selectable(st, row) {
			continue
		}
		obj, _ := st.Lookup(row.id)
		g := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
		p := inv.Rotate(g.Position.Sub(cam.Position))
		inside := p[2] < -.05 && image.Pt(int(cx-p[0]*focal/p[2]), int(cy+p[1]*focal/p[2])).In(bounds)
		if !inside && !(add && e.marked(i)) {
			continue
		}
		if primary < 0 {
			primary = i
		} else {
			extra[row.id] = true
		}
	}
	if primary < 0 {
		return
	}
	e.selected, e.anchor, e.extra = primary, primary, extra
	e.reveal()
	e.status = fmt.Sprintf("Selected    /    %d entities", 1+len(extra))
	e.layer = nil
}
