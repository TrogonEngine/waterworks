package main

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// Reuse a generated UUID field under a different component ID. It is a
// local target, with no effect on the scene graph.
type fieldTarget struct{ world.Parent }

func (fieldTarget) Schema() core.ComponentSchema {
	s := world.Parent{}.Schema()
	s.ID = 1000312
	s.Name = "game.field_target"
	return s
}

type fieldTargetPlugin struct{ core.BasePlugin }

func (fieldTargetPlugin) ID() string                  { return "test.field_target" }
func (fieldTargetPlugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (fieldTargetPlugin) Build(app *core.App) error {
	return world.Register(app, world.Define[fieldTarget](fieldTarget{}))
}

func TestInspectorEntityPicker(t *testing.T) {
	e, _ := testEditorPlugins(t, fieldTargetPlugin{})
	st, _ := world.StoreOf(e.doc.World())
	id := e.rows[e.selected].id
	obj, _ := st.Lookup(id)
	targetID := fieldTarget{}.Schema().ID
	if _, err := st.Add(obj, targetID); err != nil {
		t.Fatal(err)
	}
	parent := *st.Get(obj, world.ParentComponentID).(*world.Parent)
	e.openFields()
	panel := e.fields
	for i, f := range panel.rows {
		if f.Component == targetID {
			panel.selected = i
			break
		}
	}
	e.shortcut(key(platform.KeyEnter))
	q := e.fields
	if q == nil || q.back != panel || q.rows[0].Label != "None" {
		t.Fatal("no entity picker")
	}
	if err := e.bindReference(panel.ids, panel.rows[panel.selected], referenceChoice{id: uuid.NewV4()}); err == nil || e.doc.Dirty() {
		t.Fatal("dangling reference accepted")
	}
	for i, c := range q.choices {
		if c.id == id {
			q.selected = i
			break
		}
	}
	e.shortcut(key(platform.KeyEnter))
	check := func(want uuid.UUID) {
		t.Helper()
		obj, _ := st.Lookup(id)
		if got := st.Get(obj, targetID).(*fieldTarget).Entity; got != want {
			t.Fatal("target", got, want)
		}
		if got := *st.Get(obj, world.ParentComponentID).(*world.Parent); got != parent {
			t.Fatal("target edit reparented entity", got)
		}
	}
	check(id)
	e.shortcut(ctrl(platform.KeyZ))
	check(uuid.UUID{})
	if e.doc.Dirty() {
		t.Fatal("target undo")
	}
}
