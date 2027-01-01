package main

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
)

func TestDragThousandBottles(t *testing.T) {
	e := playEditor(t)
	for range 4 {
		if err := e.nextRoom(); err != nil {
			t.Fatal(err)
		}
	}
	original, err := e.doc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	first := slices.IndexFunc(e.rows, func(r entry) bool { return r.bottle })
	if first < 0 {
		t.Fatal("no bottle")
	}
	last := first + 999
	e.selectRow(first, false, false)
	e.selectRow(last, false, true)
	if len(e.extra) != 999 {
		t.Fatal("range", len(e.extra))
	}
	e.selectRow(first, true, false)
	if len(e.extra) != 998 {
		t.Fatal("toggle")
	}
	e.selectRow(first, true, false)
	if len(e.extra) != 999 {
		t.Fatal("extend")
	}
	e.shortcut(key(platform.KeyF))
	e.shortcut(key(platform.KeyW))
	top, dist := e.first(), e.distance
	e.handle(core.InputEvent{Kind: core.InputScroll, Device: core.DeviceMouse, Y: 10}, false, 50, 150)
	if e.first() != top+30 || dist != e.distance || len(e.packet().Rows) > e.pageSize() {
		t.Fatal("virtual scroll", e.first(), top)
	}
	e.shortcut(key(platform.KeyH))
	v, _ := world.StoreOf(e.view)
	if v.Get(e.rows[last].proxy, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh != ([16]byte{}) || e.axes() != [3]ui.Handle{} {
		t.Fatal("hidden selection exposed")
	}
	e.shortcut(key(platform.KeyH))
	h := e.axes()[0]
	if !h.Visible || !e.beginDrag(h.To[0], h.To[1]) {
		t.Fatal("no handle", h)
	}
	d := e.drag
	if len(d.others) != 999 {
		t.Fatal("targets", len(d.others))
	}
	samples := make([]time.Duration, 120)
	for i := range samples {
		at := d.origin.Add(d.unit.Mul(float32(i)))
		start := time.Now()
		if _, err := e.previewDrag(at[0], at[1], false); err != nil {
			t.Fatal(err)
		}
		samples[i] = time.Since(start)
	}
	if e.doc.Dirty() {
		t.Fatal("preview changed document")
	}
	end := d.origin.Add(d.unit.Mul(76))
	e.endDrag(end[0], end[1], true, false)
	if e.doc.Revision() != 1 || len(d.commands) != 1000 {
		t.Fatal("batch", len(d.commands), e.doc.Revision(), e.status)
	}
	st, _ := world.StoreOf(e.doc.World())
	for _, target := range append(d.others, d.dragTarget) {
		ent, _ := st.Lookup(target.row.id)
		pos := st.Get(ent, world.TransformComponentID).(*world.Transform).Position
		if pos != target.initial.Position.Add(vec{1, 0, 0}) {
			t.Fatal("missing edit", target.row.name, pos, target.initial.Position)
		}
	}
	if err := e.doc.Undo(); err != nil {
		t.Fatal(err)
	}
	after, err := e.doc.Snapshot()
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("undo did not restore all 1000", err)
	}
	slices.Sort(samples)
	t.Logf("rows %d, CPU drag p99 %s, %d writes in one undo", len(e.rows), samples[118], len(d.commands))
}

func TestPasteIntoAnotherRoom(t *testing.T) {
	e := playEditor(t)
	i := slices.IndexFunc(e.rows, func(r entry) bool { return r.name == "crate" })
	if i < 0 {
		t.Fatal("missing crate")
	}
	e.selectRow(i, false, false)
	e.shortcut(ctrl(platform.KeyC))
	if err := e.nextRoom(); err != nil {
		t.Fatal(err)
	}
	count := len(e.rows)
	for j := 1; j <= 2; j++ {
		e.shortcut(ctrl(platform.KeyV))
		if len(e.rows) != count+j || len(e.extra) != 0 || e.rows[e.selected].name != "crate" {
			t.Fatal(e.status, e.rows[e.selected])
		}
	}
}
