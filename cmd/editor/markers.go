package main

import (
	"cmp"
	"image"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
)

type markerHit struct {
	ui.Marker
	id    uuid.UUID
	depth float32
}

type pickCycle struct {
	at    image.Point
	ids   []uuid.UUID
	index int
}

// Q exposes light, trigger and transform handles. Keep the same projection,
// clipping, depth order and hit area for painting and picking.
func (e *editor) markerHits() []markerHit {
	if len(e.rows) == 0 || e.play != nil || e.mode != selectTool || e.view == nil {
		return nil
	}
	st, _ := world.StoreOf(e.doc.World())
	v, _ := world.StoreOf(e.view)
	cam := v.Get(e.camera, world.TransformComponentID).(*world.Transform)
	inv := cam.Rotation.Conjugate()
	cx, cy, focal := e.projection()
	bounds := e.dock.Viewport(e.width, e.height).Inset(10)
	var hits []markerHit
	for i, row := range e.rows {
		if row.mesh || !selectable(st, row) {
			continue
		}
		obj, _ := st.Lookup(row.id)
		g := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
		p := inv.Rotate(g.Position.Sub(cam.Position))
		if p[2] >= -.05 {
			continue
		}
		pt := image.Pt(int(cx-p[0]*focal/p[2]), int(cy+p[1]*focal/p[2]))
		if !pt.In(bounds) {
			continue
		}
		label := "+"
		if st.Has(obj, gfx.SceneLightComponentID) || st.Has(obj, gfx.SunComponentID) {
			label = "L"
		}
		if c, ok := st.Get(obj, physics.ColliderComponentID).(*physics.Collider); ok && c.Trigger {
			label = "T"
		}
		hits = append(hits, markerHit{ui.Marker{Center: pt, Label: label, Selected: e.marked(i)}, row.id, -p[2]})
	}
	slices.SortStableFunc(hits, func(a, b markerHit) int { return cmp.Compare(a.depth, b.depth) })
	return hits
}

func (e *editor) markers() []ui.Marker {
	hits := e.markerHits()
	out := make([]ui.Marker, len(hits))
	for i, h := range hits {
		out[len(hits)-1-i] = h.Marker
	}
	return out
}

func (e *editor) cyclePick(q *pixelPick, mesh uuid.UUID) uuid.UUID {
	if len(e.rows) == 0 {
		e.cycle = pickCycle{}
		return uuid.UUID{}
	}
	at := q.at
	var ids []uuid.UUID
	for _, h := range e.markerHits() {
		if at.Sub(h.Center).In(image.Rect(-10, -10, 11, 11)) {
			ids = append(ids, h.id)
		}
	}
	if mesh != (uuid.UUID{}) {
		ids = append(ids, mesh)
	}
	prev := e.cycle
	e.cycle = pickCycle{at: at, ids: ids}
	if len(ids) == 0 {
		return uuid.UUID{}
	}
	if prev.at == at && slices.Equal(prev.ids, ids) && e.rows[e.selected].id == ids[prev.index] && !q.ctrl && !q.shift {
		e.cycle.index = (prev.index + 1) % len(ids)
	}
	return ids[e.cycle.index]
}
