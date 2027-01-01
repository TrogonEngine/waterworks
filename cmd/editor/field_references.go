package main

import (
	"fmt"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/inspector"
	"github.com/trogonengine/trogon/editor/material"
)

type referenceChoice struct {
	id   uuid.UUID
	item browser.Item
}

func referenceKind(f inspector.Field) string {
	switch f.Schema.Reference {
	case "entity":
		if f.Component == world.ParentComponentID && f.Schema.ID == 1 {
			return "parent"
		}
		return "entity"
	case "asset:mesh":
		return "gltf"
	case "asset:material":
		return "material"
	}
	if strings.HasPrefix(f.Schema.Reference, "asset:") {
		return "asset"
	}
	return ""
}

// assetImporter is the importer whose assets an "asset:<type>" reference
// accepts. Types are named for what they hold; importers for their source.
func assetImporter(f inspector.Field) string {
	t := strings.TrimPrefix(f.Schema.Reference, "asset:")
	if t == "mesh" {
		return "gltf"
	}
	if t == "shader" {
		return "wgsl"
	}
	return t
}

// Both the chooser and a dragged card bind the imported mesh subasset.
func assetChoice(f inspector.Field, item browser.Item) (referenceChoice, bool) {
	if f.Schema.Kind != core.KindUUID || !strings.HasPrefix(f.Schema.Reference, "asset:") || item.Importer != assetImporter(f) {
		return referenceChoice{}, false
	}
	id := item.ID.UUID()
	if referenceKind(f) == "gltf" {
		id = meshID(item)
	}
	return referenceChoice{id, item}, true
}

func (e *editor) chooseReference(f inspector.Field) error {
	p := e.fields
	q := &schemaPanel{back: p}
	add := func(label string, id uuid.UUID, item browser.Item) {
		if !f.Mixed && id.String() == f.Value {
			q.selected = len(q.rows)
		}
		q.rows = append(q.rows, inspector.Field{Label: label, Value: id.String()})
		q.choices = append(q.choices, referenceChoice{id, item})
	}
	kind := referenceKind(f)
	switch kind {
	case "parent", "entity":
		label := "None"
		if kind == "parent" {
			label = "Scene root"
		}
		add(label, uuid.UUID{}, browser.Item{})
		for i, r := range e.rows {
			if (kind != "parent" || !e.marked(i)) && !e.doc.IsInstance(r.id) {
				add(r.name, r.id, browser.Item{})
			}
		}
	case "material", "gltf", "asset":
		if kind == "material" {
			add("Default material", uuid.UUID{}, browser.Item{})
		} else if kind == "asset" {
			add("None", uuid.UUID{}, browser.Item{})
		}
		root, err := assetRoot(e.root)
		if err != nil {
			return err
		}
		defer root.Close()
		items, err := browser.List(root)
		if err != nil {
			return err
		}
		for _, item := range items {
			if choice, ok := assetChoice(f, item); ok {
				add(item.Path, choice.id, item)
			}
		}
	default:
		return fmt.Errorf("unknown reference type")
	}
	if len(q.rows) == 0 || kind == "asset" && len(q.rows) == 1 {
		return fmt.Errorf("no matching assets")
	}
	e.fields = q
	return nil
}

func (e *editor) applyReference() {
	q := e.fields
	p := q.back
	if !e.currentFields(p) {
		return
	}
	f := p.row(p.selected)
	choice := q.choices[q.selected]
	if p.array != nil {
		if err := e.checkReference(f, choice); err != nil {
			q.message = err.Error()
			return
		}
		e.fields = p
		p.setItem(core.UUIDValue(choice.id))
		return
	}
	e.commitReference(p, f, choice)
}

func (e *editor) commitReference(p *schemaPanel, f inspector.Field, choice referenceChoice) {
	if err := e.bindReference(p.ids, f, choice); err != nil {
		e.fields.message = err.Error()
		return
	}
	e.fields = nil
	e.refresh()
	e.status = "Updated " + f.Label
}

func (e *editor) bindReference(ids []uuid.UUID, f inspector.Field, c referenceChoice) error {
	if referenceKind(f) == "parent" {
		_, err := e.doc.Reparent(ids, c.id)
		return err
	}
	if err := e.checkReference(f, c); err != nil {
		return err
	}
	return e.writeField(ids, f, func(core.Value) (core.Value, error) { return core.UUIDValue(c.id), nil })
}

func (e *editor) checkReference(f inspector.Field, c referenceChoice) error {
	switch referenceKind(f) {
	case "entity":
		if c.id != (uuid.UUID{}) {
			st, _ := world.StoreOf(e.doc.World())
			if _, ok := st.Lookup(c.id); !ok || e.doc.IsInstance(c.id) {
				return fmt.Errorf("expected a local entity")
			}
		}
	case "material":
		if c.id != (uuid.UUID{}) {
			if c.item.Importer != "material" || c.id != c.item.ID.UUID() {
				return fmt.Errorf("expected a material")
			}
			doc, err := material.Open(e.root, c.item.ID)
			if err != nil {
				return err
			}
			e.rememberMaterial(c.item.ID, doc)
		}
	case "asset":
		if c.id != (uuid.UUID{}) && (c.item.Importer != assetImporter(f) || c.id != c.item.ID.UUID()) {
			return fmt.Errorf("expected a %s asset", assetImporter(f))
		}
	case "gltf":
		if e.meshes == nil || c.item.Importer != "gltf" || c.id != meshID(c.item) {
			return fmt.Errorf("expected a mesh")
		}
		if _, err := e.meshes.load(c.item); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown reference type")
	}
	return nil
}

// Values and bit positions follow the declaration order. Numeric bounds
// alone do not identify an enum or a mask.
func enumOptions(f inspector.Field) []string {
	if f.Schema.Kind != core.KindUint {
		return nil
	}
	return optionLabels(f.Schema.Enum)
}

func optionLabels(names string) []string {
	if names == "" {
		return nil
	}
	labels := strings.Split(names, "|")
	for i, name := range labels {
		labels[i] = strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "_", " ")
	}
	return labels
}
