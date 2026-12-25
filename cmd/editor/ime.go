package main

import (
	"image"
	"math"
	"unicode/utf8"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/ui"
)

// editorIME follows input method composition (U7a, U7b, M4a.16). The
// window reports the preedit as core.InputCompose events and the committed
// text as InputText; both are recorded, so a replay composes the same way.
// The preedit is shown in the focused text field without changing it. A
// commit, with any surrounding text the input method deleted first, is one
// undo step.
type editorIME struct {
	comp core.Composition
	// group is true from a commit or delete until the next event that is
	// not its text; pushed is true once the group has a history entry.
	group, pushed bool

	// The state last sent to the platform, so it is sent only on change.
	sent               bool
	on                 bool
	area               image.Rectangle
	framebuffer, layer image.Point
	text               string
	caret, ancho       int
}

type imeTarget int

const (
	imeNone imeTarget = iota
	imeField
	imeFilter
)

// imeTarget is the text field that receives composition, matching the
// routing of InputText in editorInput.
func (e *editor) imeTarget() imeTarget {
	if e.checkout != nil || e.conflict != nil || len(e.reports) > 0 || e.lab != nil {
		return imeNone
	}
	if e.fields != nil {
		if e.fields.history != nil && e.fields.scrub == nil {
			return imeField
		}
		return imeNone
	}
	if e.filterFocus {
		return imeFilter
	}
	return imeNone
}

// composeInput applies one InputCompose event.
func (e *editor) composeInput(ev core.InputEvent) {
	g := &e.ime
	target := e.imeTarget()
	if target == imeNone && !g.comp.Active {
		return
	}
	e.layer = nil
	switch g.comp.Apply(ev) {
	case core.ComposeBegin, core.ComposeRune, core.ComposeCancel:
		g.group, g.pushed = false, false
	case core.ComposeEnd:
		if !g.group {
			g.group, g.pushed = true, false
		}
	case core.ComposeDelete:
		if !g.group {
			g.group, g.pushed = true, false
		}
		before, after := int(ev.X), int(ev.Y)
		switch target {
		case imeField:
			p := e.fields
			v := p.history[p.cursor]
			a, b := runeFloor(v.text, v.caret-before), runeCeil(v.text, v.caret+after)
			if a < b {
				prev := p.cursor
				p.replaceSpan(a, b, "")
				e.ime.merge(p, prev)
			}
		case imeFilter:
			if before > 0 {
				e.setFilter(e.filter[:runeFloor(e.filter, len(e.filter)-before)])
			}
		}
	}
}

// merge folds the entry the last edit appended into the group's first
// entry, so the whole commit undoes in one step.
func (g *editorIME) merge(p *schemaPanel, prev int) {
	if !g.group || p.cursor != prev+1 {
		return
	}
	if !g.pushed {
		g.pushed = true
		return
	}
	p.history = append(p.history[:p.cursor-1], p.history[p.cursor])
	p.cursor--
}

// endGroup closes a commit group on any event that is not its text.
func (g *editorIME) endGroup(ev core.InputEvent) {
	if ev.Kind != core.InputText && ev.Kind != core.InputCompose {
		g.group, g.pushed = false, false
	}
}

// fieldPreedit shows the composition inside the edited field: it replaces
// the selection in the displayed value and is underlined, with the input
// method's cursor.
func (g *editorIME) fieldPreedit(f *ui.FieldPanel) {
	if !g.comp.Active || !f.Editing || f.Selected < 0 || f.Selected >= len(f.Rows) {
		return
	}
	row := &f.Rows[f.Selected]
	a, b := min(f.Caret, f.Anchor), max(f.Caret, f.Anchor)
	a, b = min(max(a, 0), len(row.Value)), min(max(b, 0), len(row.Value))
	row.Value = row.Value[:a] + g.comp.Text + row.Value[b:]
	f.Preedit = [2]int{a, a + len(g.comp.Text)}
	start, end, shown := g.comp.Cursor()
	f.Caret, f.Anchor, f.NoCaret = a+start, a+end, !shown
}

// filterPreedit returns the filter as displayed while composing.
func (g *editorIME) filterPreedit(filter string, focus bool) string {
	if focus && g.comp.Active {
		return filter + g.comp.Text
	}
	return filter
}

// syncTextInput turns the input method on for the focused text field and
// keeps its caret rectangle and surrounding text current. Leaving the
// field cancels a composition.
func (e *editor) syncTextInput() {
	g := &e.ime
	target := e.imeTarget()
	if target == imeNone && g.comp.Active {
		g.comp = core.Composition{}
		g.group, g.pushed = false, false
		if e.textInput != nil {
			e.textInput.CancelComposition()
		}
		e.layer = nil
	}
	ti := e.textInput
	if ti == nil {
		return
	}
	on := target != imeNone
	if !g.sent || on != g.on {
		ti.SetTextInput(on)
		g.sent, g.on = true, on
		g.area, g.text, g.caret, g.ancho = image.Rectangle{}, "", -1, -1
	}
	if !on {
		return
	}
	text, caret, anchor := e.filter, len(e.filter), len(e.filter)
	var area image.Rectangle
	if target == imeField {
		v := e.fields.history[e.fields.cursor]
		text, caret, anchor = v.text, v.caret, v.anchor
		area = e.fieldCaret()
	} else {
		area = e.filterCaret()
	}
	// The platform expects framebuffer pixels. Changing outputs can
	// change this ratio without moving the caret in layer pixels.
	layer := image.Pt(e.width, e.height)
	buffer := layer
	if fb, ok := ti.(interface{ FramebufferSize() (int, int) }); ok {
		if w, h := fb.FramebufferSize(); w > 0 && h > 0 {
			buffer = image.Pt(w, h)
		}
	}
	if !area.Empty() && (area != g.area || buffer != g.framebuffer || layer != g.layer) {
		g.framebuffer, g.layer = buffer, layer
		sx, sy := float32(1), float32(1)
		if layer.X > 0 && layer.Y > 0 {
			sx, sy = float32(buffer.X)/float32(layer.X), float32(buffer.Y)/float32(layer.Y)
		}
		ti.SetTextInputArea(float32(area.Min.X)*sx, float32(area.Min.Y)*sy, float32(area.Dx())*sx, float32(area.Dy())*sy)
		g.area = area
	}
	if text != g.text || caret != g.caret || anchor != g.ancho {
		ti.SetTextInputSurrounding(text, caret, anchor)
		g.text, g.caret, g.ancho = text, caret, anchor
	}
}

// fieldCaret is the caret of the edited field in framebuffer pixels, as
// the field panel lays it out: label column, then the value 20 px in.
func (e *editor) fieldCaret() image.Rectangle {
	page := e.fields.packet(e.width, e.height)
	e.ime.fieldPreedit(page)
	if page.Selected < 0 || page.Selected >= len(page.Rows) {
		return image.Rectangle{}
	}
	bounds := page.Bounds(e.width, e.height)
	w := bounds.Dx()
	x0 := bounds.Min.X + 20 + w/2
	y0 := bounds.Min.Y + ui.FieldTop + page.Selected*ui.EditorRow + 6
	value := page.Rows[page.Selected].Value
	l := e.textShaper.Layout(value, 14, false)
	x := l.CaretX(min(max(page.Caret, 0), len(value)))
	if l.RTL() {
		x += float64(w-w/2-40) - l.Width()
	}
	cx := x0 + int(math.Round(x))
	return image.Rect(cx, y0, cx+2, y0+ui.EditorRow-12)
}

// filterCaret is the caret at the end of the hierarchy filter text.
func (e *editor) filterCaret() image.Rectangle {
	page := e.packet()
	f := page.Controls().Filter
	if f.Empty() {
		return image.Rectangle{}
	}
	shown := e.ime.filterPreedit(e.filter, true)
	x := f.Min.X + 10 + int(math.Round(e.textShaper.Layout(shown, 13, false).Width()))
	return image.Rect(min(x, f.Max.X-28), f.Min.Y+4, min(x, f.Max.X-28)+2, f.Max.Y-4)
}

// runeFloor moves i down to a rune start within s.
func runeFloor(s string, i int) int {
	i = min(max(i, 0), len(s))
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

// runeCeil moves i up to a rune start within s.
func runeCeil(s string, i int) int {
	i = min(max(i, 0), len(s))
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return i
}
