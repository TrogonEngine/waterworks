package main

import (
	"fmt"
	"image"
	"strconv"
	"unicode"

	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/inspector"
)

type schemaPanel struct {
	array    *arrayDraft
	scrub    *fieldScrub
	drop     *fieldDrop
	flags    *flagChanges
	back     *schemaPanel
	choices  []referenceChoice
	ids      []uuid.UUID
	rows     []inspector.Field
	selected int
	revision uint64
	source   *core.World
	history  []fieldEdit
	clip     fieldClipboard
	cursor   int
	message  string
}

func (e *editor) openFields() {
	st, _ := world.StoreOf(e.doc.World())
	ids := e.selectedIDs()
	rows := inspector.Common(st, ids)
	if len(rows) == 0 {
		e.status = "No shared fields"
		return
	}
	for i := range rows {
		if rows[i].Lane == inspector.ColourLane {
			rows[i].Value = colourHex(rows[i].Linear)
		}
	}
	e.fields = &schemaPanel{ids: ids, rows: rows, revision: e.doc.Revision(), source: e.doc.World()}
	if e.win != nil {
		e.fields.clip = e.win
	}
}

func (p *schemaPanel) packet(w, h int) *ui.FieldPanel {
	_, n := ui.FieldBounds(w, h)
	first := max(0, min(p.rowCount()-n, p.selected-n/2))
	if p.flags != nil && p.selected >= p.flags.first && p.selected < p.flags.first+n {
		first = min(p.flags.first, max(0, p.rowCount()-n))
	}
	if p.scrub != nil {
		first = max(p.scrub.first, p.selected-n+1)
	}
	f := p.row(p.selected)
	out := &ui.FieldPanel{
		CanScrub: p.back == nil && scrubStep(f) != 0,
		First:    first, Selected: p.selected - first, Total: p.rowCount(),
		Editing: p.history != nil, Message: p.message, Doc: f.Schema.Doc,
	}
	out.Title = "Component fields"
	if p.flags != nil {
		out.Title = "Layer mask"
		out.Doc = "Enter toggles each bit    [-] Mixed    Home then Enter applies    Esc cancels"
	} else if p.array != nil {
		out.Title = "Edit list"
		out.Doc = "Ins adds   Del removes   Ctrl+Up/Down moves   Home then Enter applies   Esc cancels"
	} else if p.back != nil {
		out.Title = "Choose reference"
		out.Doc = "Choose a target for " + p.back.row(p.back.selected).Label
	}
	for i := range min(n, p.rowCount()-first) {
		r := p.row(first + i)
		value := r.Value
		if names := enumOptions(r); names != nil {
			if i, err := strconv.Atoi(value); err == nil && i >= 0 && i < len(names) {
				value = names[i]
			}
		}
		if !r.Mixed && r.Schema.Kind == core.KindUint && r.Schema.Flags != "" && value != "" {
			value = flagSummary(r)
		}
		if r.Mixed {
			value = "Mixed"
		}
		if i == out.Selected && p.scrub != nil && p.scrub.moved {
			value = p.scrub.preview(r)
			out.Doc = "Release to apply    Esc to cancel"
		}
		if i == out.Selected && out.Editing {
			edit := p.history[p.cursor]
			value = edit.text
			out.Caret, out.Anchor = edit.caret, edit.anchor
		}
		line := ui.FieldLine{Label: r.Label, Value: value, ReadOnly: r.Schema.Kind == core.KindUUID && r.Schema.Reference != "" && referenceKind(r) == ""}
		if r.Lane == inspector.ColourLane {
			p.colourLine(first+i, &line)
		}
		out.Rows = append(out.Rows, line)
	}
	if p.drop != nil {
		p.drop.preview(out)
	}
	return out
}

func (e *editor) fieldPointer(ev core.InputEvent, x, y float32) {
	if ev.Device != core.DeviceMouse {
		return
	}
	p := e.fields
	if ev.Kind == core.InputScroll && p.history == nil && p.scrub == nil && p.drop == nil {
		p.selected = max(0, min(p.rowCount()-1, p.selected+int(ev.Y*3)))
		p.message = ""
		e.layer = nil
		return
	}
	if p.drop == nil && p.scrub == nil && (ev.Kind != core.InputPress || ev.Code != 0) {
		return
	}
	if e.win != nil {
		w, h := e.win.FramebufferSize()
		if w <= 0 || h <= 0 {
			p.scrub, p.drop = nil, nil
			e.layer = nil
			return
		}
		x *= float32(e.width) / float32(w)
		y *= float32(e.height) / float32(h)
	}
	if p.scrub != nil {
		e.moveField(ev, x)
		return
	}
	page := p.packet(e.width, e.height)
	bounds := page.Bounds(e.width, e.height)
	pt := image.Pt(int(x), int(y))
	if p.drop != nil {
		if ev.Kind == core.InputPointer || ev.Kind == core.InputRelease && ev.Code == 0 {
			e.moveFieldDrop(pt, page, bounds, ev.Kind == core.InputRelease)
		}
		return
	}
	if !pt.In(bounds) {
		if e.beginFieldDrop(pt) {
			return
		}
		e.fields = nil
		e.layer = nil
		return
	}
	dy := int(y) - bounds.Min.Y - ui.FieldTop
	if dy < 0 || dy/ui.EditorRow >= len(page.Rows) {
		return
	}
	if p.flags != nil {
		p.flags.first = page.First
	}
	p.selected = page.First + dy/ui.EditorRow
	p.history = nil
	if p.back == nil && int(x) < bounds.Min.X+bounds.Dx()/2 && scrubStep(p.rows[p.selected]) != 0 {
		p.scrub = &fieldScrub{origin: x, first: page.First}
		p.message = ""
		e.layer = nil
		return
	}
	e.fieldKey(key(platform.KeyEnter))
}

func (e *editor) fieldText(r rune) {
	p := e.fields
	if p.history == nil || unicode.IsControl(r) {
		return
	}
	prev := p.cursor
	p.replace(string(r))
	e.ime.merge(p, prev)
	e.layer = nil
}

func (e *editor) fieldKey(k chord) {
	p := e.fields
	f := p.row(p.selected)
	e.layer = nil
	p.message = ""
	if p.scrub != nil || p.drop != nil {
		if k.key == platform.KeyEscape {
			p.scrub, p.drop = nil, nil
		}
		return
	}
	if p.history != nil {
		if !k.ctrl && k.key == platform.KeyEscape {
			p.history = nil
		} else if !k.ctrl && (k.key == platform.KeyEnter || k.key == platform.KeyNumpadEnter) {
			s := p.history[p.cursor].text
			if p.cursor == 0 && !p.addingText() || s == "" && f.Schema.Kind != core.KindText {
				p.history = nil
				return
			}
			e.commitField(s)
		} else {
			p.editKey(k)
		}
		return
	}
	if p.array != nil && e.arrayKey(k) {
		return
	}
	switch k.key {
	case platform.KeyEscape:
		e.fields = p.back
	case platform.KeyHome:
		p.selected = 0
	case platform.KeyEnd:
		p.selected = p.rowCount() - 1
	case platform.KeyUp:
		p.selected = max(0, p.selected-1)
	case platform.KeyDown:
		p.selected = min(p.rowCount()-1, p.selected+1)
	case platform.KeyPageUp, platform.KeyPageDown:
		_, step := ui.FieldBounds(e.width, e.height)
		if k.key == platform.KeyPageUp {
			step = -step
		}
		p.selected = min(p.rowCount()-1, max(0, p.selected+step))
	case platform.KeySpace:
		if p.flags != nil && p.selected != 0 {
			p.toggleFlag()
		}
	case platform.KeyEnter, platform.KeyNumpadEnter:
		if p.flags != nil {
			if p.selected == 0 {
				e.applyFlags()
			} else {
				p.toggleFlag()
			}
			return
		}
		if p.back != nil && p.array == nil {
			if p.choices == nil {
				e.fields = p.back
				e.commitField(f.Value)
			} else {
				e.applyReference()
			}
			return
		}
		if f.Schema.Kind == core.KindArray {
			if f.Mixed {
				p.message = "Select lists with identical values to edit together"
				return
			}
			e.fields = arrayPanel(p, f)
			return
		}
		if f.Schema.Flags != "" {
			e.fields = flagPanel(p, f)
			return
		}
		if names := enumOptions(f); names != nil {
			q := &schemaPanel{back: p}
			for i, label := range names {
				value := strconv.Itoa(i)
				q.rows = append(q.rows, inspector.Field{Label: label, Value: value})
				if !f.Mixed && value == f.Value {
					q.selected = i
				}
			}
			e.fields = q
			return
		}
		switch f.Schema.Kind {
		case core.KindBool:
			e.commitField(strconv.FormatBool(f.Mixed || f.Value != "true"))
		case core.KindUUID:
			if f.Schema.Reference != "" {
				if err := e.chooseReference(f); err != nil {
					p.message = err.Error()
				}
				break
			}
			fallthrough // plain UUID data is typed like text
		default:
			s := f.Value
			if f.Mixed {
				s = ""
			}
			p.history = []fieldEdit{{text: s, caret: len(s)}}
			p.cursor = 0
		}
	}
}

func (e *editor) currentFields(p *schemaPanel) bool {
	if p.source != e.doc.World() || p.revision != e.doc.Revision() {
		e.fields = nil
		e.status = "Scene changed. Reopen the inspector."
		return false
	}
	return true
}
func (e *editor) commitField(s string) {
	p := e.fields
	if !e.currentFields(p) {
		return
	}
	f := p.row(p.selected)
	if p.array != nil {
		p.editItem(s)
		return
	}
	if f.Lane == inspector.ColourLane {
		e.applyField(p, f, func(old core.Value) (core.Value, error) { return replaceColour(old, s) })
		return
	}
	e.applyField(p, f, func(old core.Value) (core.Value, error) { return f.Replace(old, s) })
}

func (e *editor) applyField(p *schemaPanel, f inspector.Field, change func(core.Value) (core.Value, error)) {
	if err := e.writeField(p.ids, f, change); err != nil {
		p.message = err.Error()
		return
	}
	e.fields = nil
	e.refresh()
	e.status = "Updated " + f.Label
}

func (e *editor) writeField(ids []uuid.UUID, f inspector.Field, change func(core.Value) (core.Value, error)) error {
	st, _ := world.StoreOf(e.doc.World())
	ct, ok := st.Types().ByID(f.Component)
	if !ok {
		return fmt.Errorf("component unavailable")
	}
	var batch []core.Command
	for _, id := range ids {
		obj, ok := st.Lookup(id)
		if !ok || !st.Has(obj, f.Component) {
			return fmt.Errorf("selection changed")
		}
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked && !(f.Component == world.EditorInfoComponentID && f.Schema.Name == "locked") {
			return fmt.Errorf("selection contains a locked entity")
		}
		src := st.Get(obj, f.Component)
		old, _ := ct.GetField(src, f.Schema.ID)
		v, err := change(old)
		if err != nil {
			return err
		}
		if old == v {
			continue
		}
		if l, ok := src.(*gfx.SceneLight); ok {
			if f.Schema.ID == 5 && v.Float32() > l.Outer || f.Schema.ID == 6 && v.Float32() < l.Inner {
				return fmt.Errorf("inner angle must not exceed outer angle")
			}
		}
		batch = append(batch, core.SetField(id, f.Component, f.Schema.ID, v))
	}
	if len(batch) == 0 {
		return nil
	}
	return e.doc.Edit("Edit "+f.Label, batch...)
}
