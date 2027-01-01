package main

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
)

type tool uint8

const (
	selectTool tool = iota
	translate
	rotate
	scale
)

func (t tool) String() string { return [...]string{"Select", "Move", "Rotate", "Scale"}[t] }

type drag struct {
	others   []dragTarget
	commands []core.Command
	dragTarget
	revision uint64

	axis         int
	origin, unit mgl32.Vec2

	amount float32
}

func (e *editor) axes() (out [3]ui.Handle) {
	if len(e.rows) == 0 || e.play != nil || e.mode == selectTool || e.view == nil {
		return
	}
	source, _ := world.StoreOf(e.doc.World())
	row := e.rows[e.selected]
	entity, _ := source.Lookup(row.id)
	if !row.mesh || row.hidden {
		return
	}
	if info, ok := source.Get(entity, world.EditorInfoComponentID).(*world.EditorInfo); ok && (info.Locked || info.Hidden) {
		return
	}
	view, _ := world.StoreOf(e.view)
	cam := view.Get(e.camera, world.TransformComponentID).(*world.Transform)
	tr := view.Get(row.proxy, world.TransformComponentID).(*world.Transform)
	inv := cam.Rotation.Conjugate()
	p := inv.Rotate(tr.Position.Sub(cam.Position))
	if p[2] >= -.05 {
		return
	}
	cx, cy, focal := e.projection()
	center := mgl32.Vec2{cx - p[0]*focal/p[2], cy + p[1]*focal/p[2]}
	for i := range out {
		var axis vec
		axis[i] = 1
		if e.local || e.mode == scale {
			axis = tr.Rotation.Rotate(axis)
		}
		a := inv.Rotate(axis)
		if math.Abs(float64(a.Dot(p.Normalize()))) >= math.Cos(2*math.Pi/180) {
			continue
		}
		d := mgl32.Vec2{a[0] - p[0]*a[2]/p[2], -a[1] + p[1]*a[2]/p[2]}
		if d.Len() < 1e-5 {
			continue
		}
		end := center.Add(d.Normalize().Mul(76))
		l, r, b := e.dock.Sizes(e.width, e.height)
		if end[0] < float32(l+14) || end[0] > float32(e.width-r-14) || end[1] < ui.ViewTop+14 || end[1] > float32(e.height-b-14) {
			continue
		}
		out[i] = ui.Handle{From: center, To: end, Visible: true}
	}
	return
}

type dragTarget struct {
	row            entry
	initial        world.Transform
	global, parent world.GlobalTransform
}

func targetOf(st world.Store, r entry) (dragTarget, bool) {
	ent, ok := st.Lookup(r.id)
	if !ok || !r.mesh || r.hidden {
		return dragTarget{}, false
	}
	if info, ok := st.Get(ent, world.EditorInfoComponentID).(*world.EditorInfo); ok && (info.Locked || info.Hidden) {
		return dragTarget{}, false
	}
	d := dragTarget{row: r, initial: *st.Get(ent, world.TransformComponentID).(*world.Transform), global: *st.Get(ent, world.GlobalTransformComponentID).(*world.GlobalTransform), parent: world.IdentityGlobal()}
	if p, ok := st.Get(ent, world.ParentComponentID).(*world.Parent); ok {
		if parent, ok := st.Lookup(p.Entity); ok {
			if g, ok := st.Get(parent, world.GlobalTransformComponentID).(*world.GlobalTransform); ok {
				d.parent = *g
			}
		}
	}
	return d, true
}

func (e *editor) beginDrag(x, y float32) bool {
	for axis, h := range e.axes() {
		if !h.Visible || math.Abs(float64(h.To[0]-x)) > 14 || math.Abs(float64(h.To[1]-y)) > 14 {
			continue
		}
		st, _ := world.StoreOf(e.doc.World())
		r := e.rows[e.selected]
		primary, ok := targetOf(st, r)
		if !ok {
			return false
		}
		d := &drag{dragTarget: primary, axis: axis, revision: e.doc.Revision(), origin: mgl32.Vec2{x, y}, unit: mgl32.Vec2(h.To).Sub(h.From).Normalize(), commands: make([]core.Command, 0, len(e.extra)+1)}
		if len(e.extra) > 0 {
			for _, row := range e.rows {
				if !e.extra[row.id] {
					continue
				}
				if t, ok := targetOf(st, row); ok {
					d.others = append(d.others, t)
				}
			}
		}
		e.drag = d
		e.axis = axis
		return true
	}
	return false
}

func snap(value, interval float32) float32 {
	return float32(math.Round(float64(value/interval))) * interval
}

// Every preview is computed from the press pose, without accumulating
// rounding error. Only release submits a command to the edit world.
func (e *editor) previewDrag(x, y float32, ctrl bool) (core.Command, error) {
	d := e.drag
	if d == nil || len(e.rows) == 0 || e.doc.Revision() != d.revision {
		return core.Command{}, fmt.Errorf("scene changed during drag")
	}
	delta := mgl32.Vec2{x, y}.Sub(d.origin).Dot(d.unit)
	view, _ := world.StoreOf(e.view)
	d.commands = d.commands[:0]
	apply := func(t *dragTarget) error {
		cmd, err := e.previewTarget(view, d, t, delta, ctrl)
		if err == nil {
			d.commands = append(d.commands, cmd)
		}
		return err
	}
	if err := apply(&d.dragTarget); err != nil {
		return core.Command{}, err
	}
	for i := range d.others {
		if err := apply(&d.others[i]); err != nil {
			return core.Command{}, err
		}
	}
	// The proxies are roots, and world.propagate_edit runs in PostUpdate
	// after both callers (input in FixedUpdate, queued work in PreUpdate),
	// so a full propagation here only repeated that pass for every pointer
	// event: about 9,000 transforms per motion with a large scene.
	view.Touch()
	return d.commands[0], nil
}

func (e *editor) previewTarget(view world.Store, d *drag, target *dragTarget, delta float32, ctrl bool) (core.Command, error) {
	var unit vec
	unit[d.axis] = 1
	g := target.global
	var field core.FieldID
	var value core.Value
	switch e.mode {
	case translate:
		d.amount = delta / 76
		if ctrl {
			d.amount = snap(d.amount, .25)
		}
		if e.local {
			unit = g.Rotation.Rotate(unit)
		}
		v := unit.Mul(d.amount)
		g.Position = g.Position.Add(v)
		v = target.parent.Rotation.Conjugate().Rotate(v)
		for i, s := range target.parent.Scale {
			if s == 0 {
				return core.Command{}, fmt.Errorf("parent has zero scale")
			}
			v[i] /= s
		}
		field, value = 1, core.Vec3Value(target.initial.Position.Add(v))
	case rotate:
		d.amount = delta * math.Pi / 180
		if ctrl {
			d.amount = snap(d.amount, math.Pi/12)
		}
		q := mgl32.QuatRotate(d.amount, unit)
		if e.local {
			g.Rotation = g.Rotation.Mul(q)
		} else {
			g.Rotation = q.Mul(g.Rotation)
		}
		rot := target.parent.Rotation.Conjugate().Mul(g.Rotation).Normalize()
		field, value = 2, core.QuatValue([4]float32{rot.X(), rot.Y(), rot.Z(), rot.W})
	case scale:
		d.amount = delta / 100
		if ctrl {
			d.amount = snap(d.amount, .1)
		}
		s := target.initial.Scale
		s[d.axis] += d.amount
		g.Scale[d.axis] = s[d.axis] * target.parent.Scale[d.axis]
		field, value = 3, core.Vec3Value(s)
	}

	previewTransform(view, target.row, g)
	return core.SetField(target.row.id, world.TransformComponentID, field, value), nil
}

func previewTransform(view world.Store, row entry, g world.GlobalTransform) {
	tr := view.Get(row.proxy, world.TransformComponentID).(*world.Transform)
	tr.Position, tr.Scale, tr.Rotation = g.Position, g.Scale.Mul(.5), g.Rotation
	if row.imported {
		tr.Scale = g.Scale
	}
	if row.bottle {
		tr.Scale = vec{.068 * g.Scale[0], .115 * g.Scale[1], .068 * g.Scale[2]}.Mul(1.16)
	}
}
func (e *editor) endDrag(x, y float32, ctrl, cancel bool) {
	d := e.drag
	if !cancel {
		_, err := e.previewDrag(x, y, ctrl)
		if err == nil && d.amount != 0 {
			err = e.doc.Edit(e.mode.String()+" "+d.row.name, d.commands...)
		}
		if err != nil {
			e.status = err.Error()
		} else {
			e.status = e.mode.String() + "    /    " + d.row.name
		}
	}
	e.drag = nil
	e.refresh()
}
