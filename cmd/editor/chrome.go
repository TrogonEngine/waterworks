package main

import (
	"image"
	"math"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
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
	if kind != core.InputPress || e.play != nil || e.split.part != 0 {
		return false
	}
	p := ui.Editor{Width: e.width, Height: e.height, Dock: e.dock, Menu: e.menuPacket(), Empty: len(e.rows) == 0, RowCount: e.rowCount(), Orientation: e.orientation()}
	pnt := image.Pt(x, y)
	if face := max(p.ViewCubeHit(pnt), p.CompassHit(pnt)); face >= 0 {
		e.snapView(face)
		return true
	}
	l, r, b := p.Dock.Sizes(p.Width, p.Height)
	if x >= l && x < e.width-r && y >= ui.ViewTop || y >= e.height-b {
		return false
	}
	if c := p.Controls(); pnt.In(c.EmptyBlock) {
		e.chromeCommand("edit.addBlock")
		return true
	} else if pnt.In(c.EmptyAssets) {
		e.browser.open = true
		e.showAssets(0)
		e.layer = nil
		return true
	}
	if c := p.Controls(); pnt.In(c.Filter) {
		e.filterFocus = true
		e.layer = nil
		return true
	}
	if y >= ui.EditorFirst && y < ui.HierarchyFirst && x < l {
		return true
	}
	if y >= ui.HierarchyFirst && x < l {
		row := (y - ui.HierarchyFirst) / ui.EditorRow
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
	case pnt.In(c.Playtests):
		e.chromeCommand("view.agents")
	case pnt.In(c.Palette):
		e.chromeCommand("view.palette")
	case pnt.In(c.Undo):
		e.chromeCommand("edit.undo")
	case pnt.In(c.Redo):
		e.chromeCommand("edit.redo")
	case pnt.In(c.AddBlock), pnt.In(c.FirstBlock):
		e.chromeCommand("edit.addBlock")
	case pnt.In(c.Rooms):
		e.chromeCommand("view.rooms")
	case pnt.In(c.Fields):
		e.chromeCommand("view.fields")
	case pnt.In(c.Light):
		e.chromeCommand("edit.lightAdd")
	case pnt.In(c.Space):
		e.chromeCommand("tools.space")
	case pnt.In(c.Frame):
		e.chromeCommand("view.focus")
	default:
		for i, rect := range c.Tools {
			if pnt.In(rect) {
				e.chromeCommand([...]string{"tools.select", "tools.translate", "tools.rotate", "tools.scale"}[i])
				return true
			}
		}
		// The toolbar and tab strip swallow clicks between their buttons.
		return x >= l && x < e.width-r && y >= ui.EditorTop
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

// Each view cube face turns the orbit camera to look at it squarely, keeping
// the focus and distance. Top and bottom stop at the orbit's pitch limits
// (about 88 degrees) and keep the current heading.
var viewAngles = [6]struct {
	angle, tilt float32
	keepAngle   bool
}{
	{math.Pi / 2, .58, false},  // +X, right
	{-math.Pi / 2, .58, false}, // -X, left
	{0, -.96, true},            // +Y, top
	{0, 2.12, true},            // -Y, bottom
	{0, .58, false},            // +Z, front
	{math.Pi, .58, false},      // -Z, back
}

var viewNames = [6]string{"Right", "Left", "Top", "Bottom", "Front", "Back"}

func (e *editor) snapView(face int) {
	v := viewAngles[face]
	if !v.keepAngle {
		e.angle = v.angle
	}
	e.tilt = v.tilt
	e.status = viewNames[face] + " view"
	e.layer = nil
	if e.view != nil {
		st, _ := world.StoreOf(e.view)
		e.poseCamera(st)
	}
}
