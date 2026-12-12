package main

import (
	"testing"
	"uuid"
)

func TestDeleteBeforeReadback(t *testing.T) {
	e, _ := newTestEditor(t)
	original := e.rows[0].id
	clip, err := e.doc.Copy([]uuid.UUID{original})
	if err != nil {
		t.Fatal(err)
	}
	paste := func() uuid.UUID {
		ids, err := e.doc.Paste(clip)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.syncRows(ids); err != nil {
			t.Fatal(err)
		}
		return ids[original]
	}
	deleted := paste()
	e.queuePick(720, 450, false, false)
	q := e.pendingPick
	if err := e.doc.Undo(); err != nil {
		t.Fatal(err)
	}
	if err := e.syncRows(nil); err != nil {
		t.Fatal(err)
	}
	replacement := paste()
	e.selected = 0
	if e.rows[0].id == replacement {
		e.selected++
	}
	saved := e.selected
	e.applyPick(q, deleted)
	if e.selected != saved || e.pendingPick != nil {
		t.Fatal("stale click changed selection")
	}
	e.queuePick(720, 450, false, false)
	old := e.pendingPick
	e.queuePick(720, 450, false, false)
	e.applyPick(old, replacement)
	if e.selected != saved || e.pendingPick == nil {
		t.Fatal("late response consumed newer click")
	}
	e.applyPick(e.pendingPick, replacement)
	if e.rows[e.selected].id != replacement {
		t.Fatal("current click ignored")
	}
}
