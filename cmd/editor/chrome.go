package main

import (
	"image"

	"github.com/trogonengine/trogon/contracts/ui"
	"github.com/trogonengine/trogon/core"
)

func (r entry) icon() ui.EntityIcon {
	switch {
	case r.light:
		return ui.EntityLight
	case r.imported:
		return ui.EntityModel
	case r.mesh:
		return ui.EntityMesh
	}
	return ui.EntityNode
}

// Use the same commands, enabled checks and undo paths as keyboard input.
func (e *editor) chromeClick(kind core.InputKind, x, y int) bool {
	if kind != core.InputPress || e.play != nil || e.split.part != 0 || len(e.rows) == 0 {
		return false
	}
	p := ui.Editor{Width: e.width, Height: e.height, Dock: e.dock, Menu: e.menuPacket()}
	pnt := image.Pt(x, y)
	l, r, b := p.Dock.Sizes(p.Width, p.Height)
	if x >= l && x < e.width-r && y >= ui.EditorTop || y >= e.height-b {
		return false
	}
	if y >= ui.EditorFirst && x < l {
		row := (y - ui.EditorFirst) / ui.EditorRow
		i := e.first() + row
		if row >= e.pageSize() || i >= e.rowCount() || !pnt.In(p.VisibilityTarget(row)) {
			return false
		}
		if err := e.selectHierarchy(i, false, false); err != nil {
			e.status = err.Error()
			e.layer = nil
			return true
		}
		e.chromeCommand("edit.hide")
		return true
	}
	if x >= e.width-r && y > ui.EditorFirst {
		e.lightValues(&p)
	}
	c := p.Controls()
	switch {
	case pnt.In(c.Play):
		e.chromeCommand("play.start")
	case pnt.In(c.Palette):
		e.chromeCommand("view.palette")
	case pnt.In(c.Rooms):
		e.chromeCommand("view.rooms")
	case pnt.In(c.Fields):
		e.chromeCommand("view.fields")
	case pnt.In(c.Light):
		e.chromeCommand("edit.lightAdd")
	default:
		for i, rect := range c.Tools {
			if pnt.In(rect) {
				e.chromeCommand([...]string{"tools.select", "tools.translate", "tools.rotate", "tools.scale"}[i])
				return true
			}
		}
		return false
	}
	return true
}

func (e *editor) chromeCommand(id string) {
	for _, c := range commands {
		if c.id == id {
			e.execute(c)
			return
		}
	}
}

// The orientation guide follows the view independently of the local
// transformation tool. Keep the depth for ordering near-aligned axes.
func (e *editor) orientation() (out [3][3]float32) {
	inv := e.cameraRotation().Conjugate()
	for i := range out {
		var a vec
		a[i] = 1
		out[i] = inv.Rotate(a)
	}
	return out
}
