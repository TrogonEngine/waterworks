package main

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
)

func TestInspectorLightComponents(t *testing.T) {
	e, root := newTestEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	st, _ := world.StoreOf(e.doc.World())
	var rows []int
	for i, r := range e.rows {
		obj, _ := st.Lookup(r.id)
		if !st.Has(obj, gfx.SceneLightComponentID) {
			rows = append(rows, i)
		}
	}
	e.selectRow(rows[0], false, false)
	e.shortcut(ctrl(platform.KeyL))
	if !e.packet().HasLight {
		t.Fatal(e.status)
	}
	e.selectRow(rows[1], true, false)
	if e.packet().HasLight {
		t.Fatal("non-common component")
	}
	rev := e.doc.Revision()
	if err := e.doc.SetLights(e.selectedIDs(), true); err == nil || e.doc.Revision() != rev {
		t.Fatal("partial add")
	}
	e.selectRow(rows[1], false, false)
	e.shortcut(ctrl(platform.KeyL))
	fieldClick(e, 3)
	e.shortcut(key(platform.Key5))
	e.shortcut(key(platform.KeyEnter))
	e.selectRow(rows[0], true, false)
	if p := e.packet(); !p.HasLight || !p.LightMixed[0] {
		t.Fatal("expected mixed range", p.Light, e.status)
	}
	fieldClick(e, 5)
	e.shortcut(key(platform.Key2))
	e.shortcut(key(platform.KeyEnter))
	if p := e.packet(); p.LightMixed[2] || p.Light[2] != 2 || !p.LightMixed[0] {
		t.Fatal("unrelated edits", p.Light, p.LightMixed, e.status)
	}
	rev = e.doc.Revision()
	fieldMouse(e, 3, core.InputPress, 0)
	fieldMouse(e, 3, core.InputPointer, 50)
	fieldMouse(e, 3, core.InputRelease, 50)
	if e.doc.Revision() != rev+1 || e.packet().Light[0] != 10.5 {
		t.Fatal("scrub", e.status, e.packet().Light)
	}
	v, _ := world.StoreOf(e.view)
	for _, i := range rows[:2] {
		row := e.rows[i]
		proxy, ok := v.Lookup(row.id)
		if !ok || !row.light || v.Get(proxy, gfx.SceneLightComponentID).(*gfx.SceneLight).Color[0] != 2 {
			t.Fatal("preview missing light", e.status)
		}
	}
	before, err := e.doc.Snapshot()
	check(err)
	e.shortcut(ctrl(platform.KeyR))
	if p := e.packet(); p.LightMixed[0] || p.Light != lightChannels(new(gfx.DefaultSceneLight())) {
		t.Fatal("reset", p.Light, e.status)
	}
	e.shortcut(chord{platform.KeyL, true, true})
	if e.packet().HasLight {
		t.Fatal("remove")
	}
	for _, i := range rows[:2] {
		if e.rows[i].light {
			t.Fatal("preview retained light")
		}
	}
	e.shortcut(ctrl(platform.KeyZ))
	if !e.packet().HasLight {
		t.Fatal("undo remove", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	after, err := e.doc.Snapshot()
	check(err)
	if !bytes.Equal(before, after) {
		t.Fatal("undo reset")
	}
	app := e.doc.World().App()
	check(e.doc.Close())
	d, err := document.Open(app, root, e.file, true)
	check(err)
	defer d.Close()
	snapshot, err := d.Snapshot()
	check(err)
	if !bytes.Equal(before, snapshot) {
		t.Fatal("replay")
	}
	check(d.Redo())
	check(d.Redo())
	for range 7 {
		check(d.Undo())
	}
	if d.Dirty() {
		t.Fatal("did not return to original revision")
	}
}

func TestPlayLightEdits(t *testing.T) {
	e := playEditor(t)
	for range 3 {
		e.shortcut(ctrl(platform.KeyTab))
	}
	if e.file != "gallery.scene" {
		t.Fatal(e.file)
	}
	for i, r := range e.rows {
		if r.name == "slate lamp" {
			e.selectRow(i, false, false)
			break
		}
	}
	if e.rows[e.selected].name != "slate lamp" {
		t.Fatal("missing lamp")
	}
	e.shortcut(ctrl(platform.KeyL))
	for _, input := range []struct {
		index int
		key   uint16
	}{{3, platform.Key8}, {6, platform.Key4}} {
		fieldClick(e, input.index)
		e.shortcut(key(input.key))
		e.shortcut(key(platform.KeyEnter))
	}
	if p := e.packet(); !p.HasLight || p.Light[0] != 8 || p.Light[3] != 4 {
		t.Fatal("inspector", p.Light, e.status)
	}
	e.shortcut(ctrl(platform.KeyTab))
	if err := e.startPlay(); err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(e.play.view)
	matches := 0
	for i := range st.Len() {
		if l, ok := st.Get(st.At(i), gfx.SceneLightComponentID).(*gfx.SceneLight); ok && l.Range == 8 && l.Color[1] == 4 {
			matches++
		}
	}
	if err := e.stopPlay(); err != nil {
		t.Fatal(err)
	}
	if matches != 1 {
		t.Fatal("expected one updated lamp in Play", matches)
	}
}

func TestInspectorLightOptions(t *testing.T) {
	e, _ := newTestEditor(t)
	e.selectRow(0, false, false)
	e.shortcut(ctrl(platform.KeyL))
	chooseSpot := func(row int) {
		fieldMouse(e, row, core.InputPress, 92)
		fieldMouse(e, row, core.InputRelease, 92)
	}
	chooseSpot(ui.LightTypeRow)
	fieldClick(e, ui.LightShadowsRow)
	if p := e.packet(); !p.LightSpot || !p.LightShadows {
		t.Fatal(e.status)
	}
	e.selectRow(1, false, false)
	e.shortcut(ctrl(platform.KeyL))
	if err := e.editLight(7, .4, false); err != nil {
		t.Fatal(err)
	}
	e.selectRow(0, true, false)
	if p := e.packet(); !p.LightTypeMixed || !p.LightShadowsMixed || !p.LightMixed[6] {
		t.Fatal("missing mixed state", e.status)
	}
	rev := e.doc.Revision()
	if err := e.editLight(6, .45, false); err == nil || e.doc.Revision() != rev || e.packet().LightMixed[5] {
		t.Fatal("partially inverted cone", err)
	}
	fieldClick(e, ui.LightShadowsRow)
	if p := e.packet(); p.LightShadowsMixed || !p.LightShadows || !p.LightTypeMixed || e.doc.Revision() != rev+1 {
		t.Fatal("mixed toggle", e.status)
	}
	chooseSpot(ui.LightTypeRow)
	if p := e.packet(); p.LightTypeMixed || !p.LightSpot || e.doc.Revision() != rev+2 {
		t.Fatal("mixed type", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if !e.packet().LightTypeMixed {
		t.Fatal("type undo")
	}
	e.shortcut(ctrl(platform.KeyY))
	e.height = 600
	dist := e.distance
	e.handle(core.InputEvent{Kind: core.InputScroll, Device: core.DeviceMouse, Y: 10}, false, float32(e.width-100), 260)
	p := e.packet()
	if p.InspectorFirst == 0 || p.InspectorFirst != p.InspectorLimit() || dist != e.distance {
		t.Fatal("inspector scroll", p.InspectorFirst, e.distance)
	}
	fieldClick(e, ui.LightOuterRow-p.InspectorFirst)
	for _, k := range []uint16{platform.Key0, platform.KeyComma, platform.Key7, platform.KeyEnter} {
		e.shortcut(key(k))
	}
	if p := e.packet(); p.LightMixed[6] || p.Light[6] != .7 {
		t.Fatal("scrolled cone", p.Light, e.status)
	}
	v, _ := world.StoreOf(e.view)
	for _, r := range e.rows[:2] {
		l := v.Get(r.proxy, gfx.SceneLightComponentID).(*gfx.SceneLight)
		if !l.Shadows || l.Type != uint8(gfx.LightSpot) || l.Outer != .7 {
			t.Fatal("preview", l)
		}
	}
	e.shortcut(ctrl(platform.KeyZ))
	if !e.packet().LightMixed[6] {
		t.Fatal("undo cone")
	}
	e.selectRow(1, false, false)
	if e.packet().InspectorFirst != 0 {
		t.Fatal("scroll carried into another selection")
	}
}

func TestInspectorComponentClipboard(t *testing.T) {
	e, _ := newTestEditor(t)
	shortcut := func(k uint16) { e.shortcut(chord{k, true, true}) }
	snapshot := func() string {
		data, err := e.doc.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	e.selectRow(0, false, false)
	e.shortcut(ctrl(platform.KeyL))
	fieldClick(e, ui.LightShadowsRow)
	fieldClick(e, 3)
	e.shortcut(key(platform.Key5))
	e.shortcut(key(platform.KeyEnter))
	shortcut(platform.KeyC)
	shortcut(platform.KeyL)
	e.selectRow(1, false, false)
	e.shortcut(ctrl(platform.KeyL))
	e.selectRow(0, true, false)
	before := snapshot()
	if err := e.doc.PasteComponent(e.selectedIDs(), e.componentClip, "Paste light"); err == nil || snapshot() != before {
		t.Fatal("paste into missing component", err)
	}
	e.selectRow(0, false, false)
	e.shortcut(ctrl(platform.KeyL))
	e.selectRow(1, true, false)
	before = snapshot()
	rev := e.doc.Revision()
	shortcut(platform.KeyV)
	if p := e.packet(); !p.LightShadows || p.LightShadowsMixed || p.Light[0] != 5 || p.LightMixed[0] || e.doc.Revision() != rev+1 {
		t.Fatal("source removed or partial paste", p.Light, e.status)
	}
	shortcut(platform.KeyV)
	if e.doc.Revision() != rev+1 {
		t.Fatal("no-op paste added a step")
	}
	e.shortcut(ctrl(platform.KeyZ))
	if snapshot() != before {
		t.Fatal("undo light paste")
	}
	e.selectRow(0, false, false)
	pos := e.position()
	shortcut(platform.KeyB)
	shortcut(platform.KeyR)
	if e.position() != (vec{}) {
		t.Fatal("transform reset", e.status)
	}
	e.selectRow(1, true, false)
	before = snapshot()
	shortcut(platform.KeyV)
	if p := e.packet(); p.XYZ != pos || p.Mixed != [3]bool{} {
		t.Fatal("paste transform", p.XYZ, e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if snapshot() != before {
		t.Fatal("undo transform paste")
	}
}
