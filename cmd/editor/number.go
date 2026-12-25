package main

import (
	"math"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/inspector"
)

// The document stays untouched until Enter or the end of a scrub.
// Keyboard undo and redo belong to this field while it has focus.
type numberEdit struct {
	light          int
	field          tool // translate, rotate or scale: the edited row
	x, delta       float32
	pressed, scrub bool
	targets        []dragTarget
	history        []string
	cursor         int
}

func (n *numberEdit) text() string { return n.history[n.cursor] }
func (n *numberEdit) set(s string) {
	if len(s) > inspector.MaxInput || n.cursor > 0 && s == n.text() {
		return
	}
	n.history = append(n.history[:n.cursor+1], s)
	if len(n.history) > 128 {
		n.history = n.history[1:]
	}
	n.cursor = len(n.history) - 1
}

func (e *editor) inspectorValues(p *ui.Editor) {
	if len(e.rows) == 0 {
		return
	}
	st, _ := world.StoreOf(e.doc.World())
	obj, _ := st.Lookup(e.rows[e.selected].id)
	tr := st.Get(obj, world.TransformComponentID).(*world.Transform)
	p.XYZ = e.mode.channels(tr)
	for row, t := range transformRows {
		p.Transform[row] = t.channels(tr)
	}
	field := e.mode.transformField()
	p.TransformLabel = "LOCAL " + strings.ToUpper(field.Name)
	if field.Unit != "" {
		p.TransformLabel += "    /    " + field.Unit
	}
	if len(e.extra) > 0 {
		for id := range e.extra {
			obj, ok := st.Lookup(id)
			if !ok {
				continue
			}
			other := st.Get(obj, world.TransformComponentID).(*world.Transform)
			for i, v := range e.mode.channels(other) {
				p.Mixed[i] = p.Mixed[i] || p.XYZ[i] != v
			}
			for row, t := range transformRows {
				for i, v := range t.channels(other) {
					p.TransformMixed[row][i] = p.TransformMixed[row][i] || p.Transform[row][i] != v
				}
			}
		}
	}
	e.lightValues(p)
	if n := e.number; n != nil {
		p.LightFocus = n.light
		p.NumberRow = transformRow(n.field)
		p.NumberFocus = true
		p.NumberText = n.text()
		if n.scrub {
			p.NumberText = strconv.FormatFloat(float64(n.delta), 'f', 3, 32) + " delta"
		}
	}
}

func (e *editor) numberPointer(kind core.InputKind, x, y float32) bool {
	if len(e.rows) == 0 {
		e.number = nil
		return false
	}
	_, r, b := e.dock.Sizes(e.width, e.height)
	if kind == core.InputPress {
		if e.number != nil {
			e.cancelNumber()
		}
		offset := int(y) - ui.NumberTop
		if x < float32(e.width-r+16) || x >= float32(e.width-16) || offset < 0 || offset/ui.NumberStride >= ui.LightRows || offset%ui.NumberStride >= ui.EditorRow || int(y) >= e.height-b {
			return false
		}
		index := offset / ui.NumberStride
		if ui.NumberTop+index*ui.NumberStride+ui.EditorRow > e.height-b-4 {
			return false
		}
		p := ui.Editor{Width: e.width, Height: e.height, Dock: e.dock}
		e.inspectorValues(&p)
		index += p.InspectorFirst
		var v float32
		var mixed bool
		var field tool
		channel := 0
		if index < 3 {
			col := ui.TransformColumn(e.width, r, int(x))
			if col < 0 {
				return false
			}
			e.axis, field = col, transformRows[index]
			v, mixed = p.Transform[index][col], p.TransformMixed[index][col]
		} else {
			if !p.HasLight {
				return false
			}
			channel = index - 2
			switch index {
			case ui.LightTypeRow:
				kind := gfx.LightPoint
				if int(x) >= e.width-r+r/2 {
					kind = gfx.LightSpot
				}
				e.setLightOption(1, core.UintValue(uint64(kind)))
				return true
			case ui.LightShadowsRow:
				e.setLightOption(7, core.BoolValue(p.LightShadowsMixed || !p.LightShadows))
				return true
			case ui.LightInnerRow, ui.LightOuterRow:
				channel = index - ui.LightInnerRow + 6
			default:
				if index >= ui.LightRows {
					return false
				}
			}
			v, mixed = p.Light[channel-1], p.LightMixed[channel-1]
		}
		value := ""
		if !mixed {
			value = strconv.FormatFloat(float64(v), 'g', -1, 32)
		}
		e.number = &numberEdit{x: x, pressed: true, history: []string{value}, light: channel, field: field}
		e.layer = nil
		return true
	}
	n := e.number
	if n == nil || !n.pressed {
		return false
	}
	if n.scrub || math.Abs(float64(x-n.x)) >= 3 {
		if !n.scrub && n.light == 0 {
			st, _ := world.StoreOf(e.doc.World())
			for i, r := range e.rows {
				if e.marked(i) {
					if target, ok := targetOf(st, r); ok {
						n.targets = append(n.targets, target)
					}
				}
			}
		}
		n.scrub = true
		n.delta = (x - n.x) / 100
		if n.light == 0 {
			if n.field == rotate {
				n.delta = x - n.x
			}
			view, _ := world.StoreOf(e.view)
			for _, target := range n.targets {
				local := target.initial
				n.field.editChannel(&local, e.axis, n.delta, true)
				previewTransform(view, target.row, world.Compose(target.parent, local))
			}
			view.Touch()
			view.Propagate()
		}
		e.layer = nil
	}
	if kind == core.InputRelease {
		n.pressed = false
		if n.scrub {
			e.commitNumber(n.delta, true)
		}
	}
	return true
}

func (e *editor) cancelNumber() {
	preview := e.number != nil && e.number.scrub
	e.number = nil
	e.layer = nil
	if preview {
		e.refresh()
	}
}
func (e *editor) commitNumber(value float32, relative bool) {
	if len(e.rows) == 0 {
		e.number = nil
		return
	}
	if n := e.number; n != nil && n.light > 0 {
		e.cancelNumber()
		if err := e.editLight(n.light, value, relative); err != nil {
			e.status = err.Error()
		} else {
			e.status = "Updated light"
		}
		e.refresh()
		return
	}
	t := e.mode
	if e.number != nil {
		t = e.number.field
	}
	st, _ := world.StoreOf(e.doc.World())
	field := t.transformField()
	var cmds []core.Command
	for i, r := range e.rows {
		if !e.marked(i) {
			continue
		}
		obj, _ := st.Lookup(r.id)
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
			e.status = "Selection contains a locked entity"
			e.cancelNumber()
			return
		}
		local := *st.Get(obj, world.TransformComponentID).(*world.Transform)
		if !t.editChannel(&local, e.axis, value, relative) {
			continue
		}
		out, _ := local.GetField(field.ID)
		cmds = append(cmds, core.SetField(r.id, world.TransformComponentID, field.ID, out))
	}
	e.cancelNumber()
	if len(cmds) > 0 {
		if err := e.doc.Edit("Edit local "+field.Name, cmds...); err != nil {
			e.status = err.Error()
		} else {
			e.status = "Updated local " + field.Name
		}
		e.refresh()
	}
}

func (e *editor) numberKey(k chord) {
	if e.number == nil || len(e.rows) == 0 {
		e.number = nil
		return
	}
	n := e.number
	e.layer = nil
	if k.key == platform.KeyEscape {
		e.cancelNumber()
		return
	}
	if n.pressed {
		return
	}
	if k.ctrl {
		switch {
		case k.key == platform.KeyZ && !k.shift:
			n.cursor = max(0, n.cursor-1)
		case k.key == platform.KeyY || k.key == platform.KeyZ && k.shift:
			n.cursor = min(len(n.history)-1, n.cursor+1)
		case k.key == platform.KeyA:
			n.set("")
		}
		return
	}
	s := n.text()
	switch k.key {
	case platform.KeyEnter, platform.KeyNumpadEnter:
		if s == "" || n.cursor == 0 {
			e.cancelNumber()
			return
		}
		field := n.field.transformField()
		if n.light > 0 {
			schema := gfx.SceneLight{}.Schema()
			raw, _ := schema.Field(lightField(n.light))
			field = *raw
		}
		low, high := float32(-math.MaxFloat32), float32(math.MaxFloat32)
		if field.HasMin {
			low = float32(field.Min)
		}
		if field.HasMax {
			high = float32(field.Max)
		}
		v, err := inspector.Number(s, low, high, field.Unit)
		if err != nil {
			e.status = err.Error()
			e.dock.SelectionTab = false
			return
		}
		e.commitNumber(v, false)
	case platform.KeyBackspace:
		if n.cursor == 0 {
			n.set("")
		} else if len(s) > 0 {
			n.set(s[:len(s)-1])
		}
	case platform.KeyDelete:
		n.set("")
	default:
		if c := numberChar(k); c != "" {
			if n.cursor == 0 {
				s = ""
			}
			n.set(s + c)
		}
	}
}

func numberChar(k chord) string {
	if k.key >= platform.KeyNumpad1 && k.key <= platform.KeyNumpad0 {
		return string("1234567890"[k.key-platform.KeyNumpad1])
	}
	if k.key >= platform.Key1 && k.key <= platform.Key0 {
		if k.shift {
			return strings.TrimSpace(string("       *()"[k.key-platform.Key1]))
		}
		return string("1234567890"[k.key-platform.Key1])
	}
	switch k.key {
	case platform.KeyMinus, platform.KeyNumpadSubtract:
		return "-"
	case platform.KeyEqual, platform.KeyNumpadAdd:
		return "+"
	case platform.KeyNumpadMultiply:
		return "*"
	case platform.KeySlash, platform.KeyNumpadDivide:
		return "/"
	case platform.KeyComma:
		return ","
	case platform.KeyPeriod, platform.KeyNumpadDecimal:
		return "."
	case platform.KeyE:
		return "e"
	}
	return ""
}

// transformRows are the inspector's position, rotation and scale rows.
var transformRows = [3]tool{translate, rotate, scale}

func transformRow(t tool) int {
	switch t {
	case rotate:
		return 1
	case scale:
		return 2
	}
	return 0
}
