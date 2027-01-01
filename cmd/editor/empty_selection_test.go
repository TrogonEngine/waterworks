package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
)

func TestEmptySelectionWorkspace(t *testing.T) {
	e := playEditor(t)
	if err := os.WriteFile(filepath.Join(e.root, "sluice.scene"), []byte(`{"schema_version":1,"entities":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	e.selectRow(1, false, false)
	e.selectRow(2, true, false)
	stale := e.rows[1].id
	if err := e.nextRoom(); err != nil {
		t.Fatal(err)
	}
	checkEmpty := func(e *editor) {
		t.Helper()
		if e.file != "sluice.scene" || len(e.rows) != 0 || e.primaryRow() != -1 || e.scroll != 0 || e.selected != 0 || e.anchor != 0 || len(e.extra) != 0 || e.marked(0) || len(e.selectedIDs()) != 0 {
			t.Fatal("stale selection", e.file, len(e.rows), e.primaryRow(), e.extra)
		}
	}
	checkEmpty(e)
	rev := e.doc.Revision()
	e.toggleVisibility()
	e.mode = translate
	var packet ui.Editor
	e.inspectorValues(&packet)
	if packet.TransformLabel != "" || e.axes() != ([3]ui.Handle{}) || e.beginDrag(0, 0) || e.numberPointer(core.InputPress, float32(e.width-40), ui.NumberTop+3) {
		t.Fatal("empty inspector or gizmo still active")
	}
	e.mode = selectTool
	e.selectBox(image.Rect(0, 0, e.width, e.height), true)
	e.queuePick(640, 360, false, false)
	if e.pendingPick != nil || len(e.markers()) != 0 || e.cyclePick(&pixelPick{}, stale) != (uuid.UUID{}) {
		t.Fatal("picked a stale object")
	}
	if e.movePicker() == nil || e.moveSelection("pumps.scene", false) == nil || e.selectHierarchy(0, false, false) == nil {
		t.Fatal("accepted missing selection")
	}
	if e.doc.Revision() != rev || e.doc.Dirty() {
		t.Fatal("edited empty document")
	}
	e.angle, e.distance = 1.25, 17
	if err := e.saveWorkspace(); err != nil {
		t.Fatal(err)
	}
	restored := launchWorkspace(t, e.root, true)
	checkEmpty(restored)
	if restored.angle != e.angle || restored.distance != e.distance {
		t.Fatal("lost empty scene camera")
	}
	if err := restored.toggleHierarchy(); err != nil {
		t.Fatal(err)
	}
	for i := 0; restored.buildingHierarchy() && i < 32; i++ {
		restored.indexRooms()
	}
	checkEmpty(restored)
	if restored.buildingHierarchy() || restored.rowCount() == 0 {
		t.Fatal("other rooms missing")
	}
	if err := restored.selectHierarchy(0, false, false); err != nil {
		t.Fatal(err)
	}
	if restored.file != "waterworks.scene" || restored.primaryRow() != 0 || len(restored.selectedIDs()) != 1 {
		t.Fatal("cannot select another room")
	}
}

// Play, eject, pick and stop on a room with no entities, then undo the
// first block while its field panel and number edit are open.
func TestEmptyScenePlayAndUndo(t *testing.T) {
	e := playEditor(t)
	if err := os.WriteFile(filepath.Join(e.root, "sluice.scene"), []byte(`{"schema_version":1,"entities":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.nextRoom(); err != nil || len(e.rows) != 0 {
		t.Fatal(err, len(e.rows))
	}
	if err := e.startPlay(); err != nil {
		t.Fatal(err)
	} else {
		for range 4 {
			e.drivePlay()
		}
		e.chromeCommand("play.eject")
		e.queuePick(640, 360, false, false)
		for _, id := range []string{"edit.hide", "edit.next", "view.focus", "edit.copy", "edit.transformReset", "play.keep"} {
			e.chromeCommand(id)
		}
		if p := e.packet(); !p.Empty || p.Selected != -1 {
			t.Fatal("phantom play selection")
		}
		if err := e.stopPlay(); err != nil {
			t.Fatal(err)
		}
	}
	if p := e.packet(); !p.Empty || len(e.rows) != 0 || e.doc.Dirty() {
		t.Fatal("play edited empty room", e.status)
	}
	e.chromeCommand("edit.addBlock")
	if len(e.rows) != 1 {
		t.Fatal(e.status)
	}
	e.chromeCommand("view.fields")
	if e.fields == nil {
		t.Fatal("no field panel", e.status)
	}
	e.number = &numberEdit{}
	e.chromeCommand("edit.undo")
	if len(e.rows) != 0 || e.fields != nil || e.number != nil || e.drag != nil || len(e.extra) != 0 {
		t.Fatal("stale panels after undo", len(e.rows), e.status)
	}
	p := e.packet()
	if !p.Empty || p.Fields != nil {
		t.Fatal("packet after undo")
	}
	e.number = &numberEdit{}
	e.numberKey(key(platform.KeyEnter))
	e.number = &numberEdit{}
	e.commitNumber(1, false)
	if e.doc.Dirty() {
		t.Fatal("edited empty room")
	}
}
