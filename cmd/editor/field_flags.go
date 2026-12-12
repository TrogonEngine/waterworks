package main

import (
	"strings"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/inspector"
)

// Only explicitly set or cleared bits change. Mixed bits can cycle back to
// their original state before committing the group as one undo step.
type flagChanges struct {
	set, clear uint64
	first      int // keep checkboxes stationary under repeated clicks
}

func flagSummary(f inspector.Field) string {
	if f.Bits == 0 {
		return "None"
	}
	var active []string
	for i, name := range optionLabels(f.Schema.Flags) {
		if f.Bits&(1<<i) != 0 {
			active = append(active, name)
		}
	}
	return strings.Join(active, ", ")
}

func flagPanel(parent *schemaPanel, f inspector.Field) *schemaPanel {
	p := &schemaPanel{back: parent, ids: parent.ids, flags: new(flagChanges), selected: 1}
	p.rows = append(p.rows, inspector.Field{Label: "Apply changes", Value: f.Label})
	for i, name := range optionLabels(f.Schema.Flags) {
		p.rows = append(p.rows, inspector.Field{Label: name, Value: p.flags.state(f, 1<<i)})
	}
	return p
}

func (d *flagChanges) state(f inspector.Field, bit uint64) string {
	switch {
	case d.set&bit != 0:
		return "[x]"
	case d.clear&bit != 0:
		return "[ ]"
	case f.MixedBits&bit != 0:
		return "[-]"
	case f.Bits&bit != 0:
		return "[x]"
	default:
		return "[ ]"
	}
}

func (p *schemaPanel) toggleFlag() {
	f := p.back.row(p.back.selected)
	bit := uint64(1) << (p.selected - 1)
	d := p.flags
	switch {
	case d.set&bit != 0:
		d.set &^= bit
		if f.MixedBits&bit != 0 {
			d.clear |= bit
		}
	case d.clear&bit != 0:
		d.clear &^= bit
	case f.MixedBits&bit != 0 || f.Bits&bit == 0:
		d.set |= bit
	default:
		d.clear |= bit
	}
	p.rows[p.selected].Value = d.state(f, bit)
}

func (e *editor) applyFlags() {
	q := e.fields
	p := q.back
	if !e.currentFields(p) {
		return
	}
	f := p.row(p.selected)
	if p.array != nil {
		e.fields = p
		p.setItem(core.UintValue(f.Bits&^q.flags.clear | q.flags.set))
		return
	}
	e.applyField(q, f, func(old core.Value) (core.Value, error) {
		return core.UintValue(old.Uint()&^q.flags.clear | q.flags.set), nil
	})
}
