package main

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/inspector"
)

// Retain only the final array in the process table. Drafts are private
// copies, including when several selected entities share the same list.
type arrayDraft struct {
	field  inspector.Field
	values []core.Value
}

// Row zero applies the whole list. The last row opens an editor for a
// new value without inserting a placeholder that might violate the schema.
func arrayPanel(parent *schemaPanel, f inspector.Field) *schemaPanel {
	d := &arrayDraft{field: f, values: make([]core.Value, f.Array.Len())}
	p := &schemaPanel{back: parent, ids: parent.ids, array: d, source: parent.source, revision: parent.revision, clip: parent.clip, selected: 1}
	for i := range d.values {
		d.values[i] = f.Array.At(i)
	}
	return p
}

// A list can contain 65,536 elements. Only materialize labels and value
// strings for the visible page and the active item.
func (p *schemaPanel) rowCount() int {
	if p.array != nil {
		return len(p.array.values) + 2
	}
	return len(p.rows)
}

func (p *schemaPanel) row(index int) inspector.Field {
	d := p.array
	if d == nil {
		return p.rows[index]
	}
	n := len(d.values)
	f := d.field
	switch index {
	case 0:
		return inspector.Field{Label: "Apply changes", Value: fmt.Sprintf("%s (%d/%d)", f.Label, n, f.Schema.MaxItems)}
	case n + 1:
		return inspector.Field{Component: f.Component, Schema: f.Schema.ElementSchema(), Label: "Add item"}
	}
	i := index - 1
	v := d.values[i]
	row := inspector.Field{Component: d.field.Component, Schema: d.field.Schema.ElementSchema(), Label: fmt.Sprintf("%s [%d]", d.field.Schema.Name, i)}
	switch v.Kind() {
	case core.KindText:
		row.Value = v.Text().String()
	case core.KindUUID:
		row.Value = v.UUID().String()
	default:
		row.Value = string(world.AppendJSONValue(nil, v))
	}
	if row.Schema.Flags != "" {
		row.Bits = v.Uint()
	}
	return row
}

func (p *schemaPanel) addingText() bool {
	return p.array != nil && p.selected == p.rowCount()-1 && p.array.field.Schema.Element == core.KindText
}

func (p *schemaPanel) editItem(text string) {
	f := p.array.field.Schema.ElementSchema()
	var v core.Value
	var err error
	if f.Kind == core.KindText {
		var s core.Text
		s, err = core.NewText(text)
		v = core.TextValue(s)
	} else {
		v, err = world.ParseJSONValue(&f, []byte(text))
	}
	if err != nil {
		p.message = err.Error()
		return
	}
	p.setItem(v)
}

func (p *schemaPanel) setItem(v core.Value) {
	d := p.array
	f := d.field.Schema.ElementSchema()
	if err := f.ValidateValue(v); err != nil {
		p.message = err.Error()
		return
	}
	i := p.selected - 1
	if i == len(d.values) {
		if i >= int(d.field.Schema.MaxItems) {
			p.message = "List is full"
			return
		}
		d.values = append(d.values, v)
	} else {
		d.values[i] = v
	}
	p.history = nil
	p.message = ""
}

func (e *editor) arrayKey(k chord) bool {
	p := e.fields
	d := p.array
	i := p.selected - 1
	n := len(d.values)
	switch k.key {
	case platform.KeyUp, platform.KeyDown:
		if !k.ctrl {
			return false
		}
		j := i - 1
		if k.key == platform.KeyDown {
			j = i + 1
		}
		if i >= 0 && i < n && j >= 0 && j < n {
			d.values[i], d.values[j] = d.values[j], d.values[i]
			p.selected = j + 1
		}
	case platform.KeyDelete:
		if i >= 0 && i < n {
			d.values = slices.Delete(d.values, i, i+1)
		}
	case platform.KeyInsert:
		p.selected = n + 1
		e.fieldKey(key(platform.KeyEnter))
	case platform.KeyEnter, platform.KeyNumpadEnter:
		if i == -1 {
			e.applyArray()
		} else if i == n && n >= int(d.field.Schema.MaxItems) {
			p.message = "List is full"
		} else {
			return false
		}
	default:
		return false
	}
	return true
}

func (e *editor) applyArray() {
	p := e.fields
	if !e.currentFields(p) {
		return
	}
	d := p.array
	if err := d.field.Schema.ValidateArray(d.values); err != nil {
		p.message = err.Error()
		return
	}
	a, err := core.NewArray(d.field.Schema.Element, d.values)
	if err != nil {
		p.message = err.Error()
		return
	}
	e.applyField(p, d.field, func(old core.Value) (core.Value, error) {
		if old.Array() != d.field.Array {
			return old, fmt.Errorf("list changed; reopen the inspector")
		}
		return core.ArrayValue(a), nil
	})
}
