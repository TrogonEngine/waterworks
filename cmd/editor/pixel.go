package main

import (
	"image"
	"math"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
)

type pixelPick struct {
	play            *play
	doc             *document.Document
	epoch, revision uint64
	at              image.Point
	x, y            float32
	ctrl, shift     bool
}

func (e *editor) queuePick(x, y float32, ctrl, shift bool) {
	if len(e.rows) == 0 && e.play == nil {
		e.pendingPick = nil
		return
	}
	r := e.dock.Viewport(e.width, e.height)
	if r.Empty() {
		return
	}
	e.pendingPick = &pixelPick{
		at:   image.Pt(int(math.Round(float64(x))), int(math.Round(float64(y)))),
		play: e.play, doc: e.doc, epoch: e.doc.World().Epoch(), revision: e.doc.Revision(),
		x:    (x - float32(r.Min.X)) / float32(r.Dx()),
		y:    (y - float32(r.Min.Y)) / float32(r.Dy()),
		ctrl: ctrl, shift: shift,
	}
}

func (e *editor) readPick(a *core.App, ctx *core.SystemCtx) {
	q := e.pendingPick
	p, ok := ctx.MustResource[*gfx.Packets]().Front()
	r, supported := ctx.MustResource[gfx.Renderer]().(gfx.IDReader)
	if !ok || !supported {
		e.pendingPick = nil
		e.status = "Picking unavailable"
		e.layer = nil
		return
	}
	ids, err := r.ReadIDs(p)
	if err == nil {
		id := ids.At(int(q.x*float32(ids.Width)), int(q.y*float32(ids.Height)))
		// Editing the preview world is only safe outside the render system.
		err = a.Post(func() { e.applyPick(q, id) })
	}
	if err != nil {
		e.pendingPick = nil
		e.status = err.Error()
		e.layer = nil
	}
}

func (e *editor) applyPick(q *pixelPick, id uuid.UUID) {
	if e.pendingPick != q {
		return
	}
	e.pendingPick = nil
	if e.play != q.play || e.doc != q.doc || e.doc.World().Epoch() != q.epoch || e.doc.Revision() != q.revision {
		return
	}
	if e.play != nil {
		if e.play.ejected {
			e.selectPlay(id, q.ctrl || q.shift)
		}
		return
	}
	id = e.cyclePick(q, id)
	st, _ := world.StoreOf(e.doc.World())
	for i, row := range e.rows {
		if row.id == id && selectable(st, row) {
			e.selectRow(i, q.ctrl, q.shift)
			e.status = "Selected    /    " + e.rows[e.selected].name
			e.refresh()
			return
		}
	}
}
