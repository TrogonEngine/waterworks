package main

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/extension"
)

// raise is a plugin tool that moves the selection up in one edit.
type raise struct {
	core.BasePlugin
	got []uuid.UUID
}

func (*raise) ID() string { return "test.raise" }
func (p *raise) Build(a *core.App) error {
	return extension.Commands(a).Register(extension.Command{ID: "test.raise", Label: "Raise", Run: func(c extension.Context) error {
		p.got = c.Selection
		if len(c.Selection) != 1 {
			return errors.New("raise: select one entity")
		}
		st, _ := world.StoreOf(c.Document.World())
		obj, _ := st.Lookup(c.Selection[0])
		pos := st.Get(obj, world.TransformComponentID).(*world.Transform).Position
		pos[1] += 3
		return c.Document.Edit("Raise", core.SetField(c.Selection[0], world.TransformComponentID, 1, core.Vec3Value(pos)))
	}})
}

func TestExtensionCommandInPalette(t *testing.T) {
	tool := &raise{}
	e, _ := testEditorPlugins(t, tool)
	palette := func() {
		t.Helper()
		e.shortcut(chord{platform.KeyP, true, true})
		for _, k := range []uint16{platform.KeyR, platform.KeyA, platform.KeyI, platform.KeyS, platform.KeyE} {
			e.shortcut(key(k))
		}
		if m := e.menuPacket(); len(m.Items) != 1 || m.Items[0].Label != "Raise" || m.Items[0].Disabled {
			t.Fatal(m)
		}
		e.shortcut(key(platform.KeyEnter))
	}
	// An empty selection must fail before the tool looks up its first entity.
	if err := extension.Commands(e.doc.World().App()).Run(tool.ID(), extension.Context{Document: e.doc}); err == nil || e.doc.Dirty() {
		t.Fatal("empty selection", err)
	}
	before := e.position()
	palette()
	want := before
	want[1] += 3
	if !slices.Equal(tool.got, e.selectedIDs()) || len(tool.got) != 1 || e.position() != want || e.menu.group != "" {
		t.Fatal("raise", tool.got, e.position(), e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if e.position() != before || e.doc.Dirty() {
		t.Fatal("undo", e.position())
	}
	e.selectRow((e.selected+1)%len(e.rows), true, false)
	palette()
	if len(tool.got) != 2 || e.status != "raise: select one entity" || e.doc.Dirty() {
		t.Fatal("error not shown", tool.got, e.status)
	}
}
