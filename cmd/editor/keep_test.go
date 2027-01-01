package main

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
)

func TestEjectRemintsReferences(t *testing.T) {
	e := playEditor(t)
	if err := e.startPlay(); err != nil {
		t.Fatal(err)
	}
	play, _ := world.StoreOf(e.play.view)
	edit, _ := world.StoreOf(e.doc.World())
	base := edit.Len()
	parent, child := world.DeriveID(812, 1), world.DeriveID(812, 2)
	for _, id := range []uuid.UUID{parent, child} {
		obj, err := play.Spawn(id)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := play.Add(obj, world.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		tr.(*world.Transform).Position[1] = 3
		if id == child {
			raw, err := play.Add(obj, world.ParentComponentID)
			if err != nil {
				t.Fatal(err)
			}
			raw.(*world.Parent).Entity = parent
		}
		info, err := play.Add(obj, world.EditorInfoComponentID)
		if err != nil {
			t.Fatal(err)
		}
		info.(*world.EditorInfo).Locked = true
	}
	play.Propagate()
	e.shortcut(key(platform.KeyF1 + 7))
	pick := func(id uuid.UUID, ctrl bool) {
		e.queuePick(720, 450, ctrl, false)
		e.applyPick(e.pendingPick, id)
	}
	pick(child, false)
	if err := e.keepPlay(); err == nil || edit.Len() != base {
		t.Fatal("orphaned child was copied")
	}
	pick(parent, true)
	e.shortcut(ctrl(platform.KeyK))
	if edit.Len() != base+2 || !e.doc.Dirty() {
		t.Fatal(e.status)
	}
	if err := e.stopPlay(); err != nil {
		t.Fatal(err)
	}
	var a, b uuid.UUID
	for i := range edit.Len() {
		obj := edit.At(i)
		if id := edit.ID(obj); id == parent || id == child {
			t.Fatal("runtime identity survived")
		}
		tr, ok := edit.Get(obj, world.TransformComponentID).(*world.Transform)
		if !ok || tr.Position[1] != 3 {
			continue
		}
		if ref, ok := edit.Get(obj, world.ParentComponentID).(*world.Parent); ok {
			if p, ok := edit.Lookup(ref.Entity); ok && edit.Get(p, world.TransformComponentID).(*world.Transform).Position[1] == 3 {
				a, b = ref.Entity, edit.ID(obj)
				if edit.Has(obj, world.EditorInfoComponentID) || edit.Has(p, world.EditorInfoComponentID) {
					t.Fatal("editor-only data survived")
				}
			}
		}
	}
	if a == (uuid.UUID{}) || a == b {
		t.Fatal("missing remapped parent")
	}
	if err := e.doc.Undo(); err != nil || edit.Len() != base || e.doc.Dirty() {
		t.Fatal("undo", err)
	}
	if err := e.doc.Redo(); err != nil {
		t.Fatal(err)
	}
	obj, ok := edit.Lookup(b)
	if !ok || edit.Get(obj, world.ParentComponentID).(*world.Parent).Entity != a {
		t.Fatal("redo changed ids")
	}
}
