package main

import (
	"testing"

	"github.com/trogonengine/trogon/agents/proposal"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
)

func TestMissionManualTools(t *testing.T) {
	e := playEditor(t)
	original := ui.Dock{Left: 3100, Right: 2100, Bottom: 1500}
	e.dock = original
	if err := e.addBlock(); err != nil {
		t.Fatal(err)
	}
	position, revision := e.position(), e.doc.Revision()
	e.openMission(false)
	l := e.lab
	p := e.packet()
	clickLab(e, p.Controls().Tools[rotate])
	if e.mode != rotate || e.lab != l {
		t.Fatal("toolbar missed with custom manual dock", e.mode)
	}
	e.shortcut(key(platform.KeyW))
	if e.mode != translate || e.lab != l {
		t.Fatal("tool shortcut closed workspace")
	}
	h := e.axes()[0]
	if !h.Visible {
		t.Fatal("missing handle")
	}
	mouse := func(kind core.InputKind, x, y float32) {
		t.Helper()
		e.handle(core.InputEvent{Kind: kind, Device: core.DeviceMouse}, false, x, y)
	}
	begin := func() {
		t.Helper()
		mouse(core.InputPress, h.To[0], h.To[1])
		if e.drag == nil || e.lab != l {
			t.Fatal("workspace swallowed drag")
		}
		mouse(core.InputPointer, h.To[0]+76, h.To[1])
		if e.doc.Revision() != revision {
			t.Fatal("preview wrote scene")
		}
	}
	for _, ev := range []core.InputEvent{
		{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyEscape},
		{Kind: core.InputFocus},
		{Kind: core.InputReset},
	} {
		begin()
		e.handle(ev, false, 0, 0)
		if e.drag != nil || e.position() != position || e.lab != l {
			t.Fatal("failed to cancel drag", ev)
		}
	}
	begin()
	mouse(core.InputRelease, h.To[0]+76, h.To[1])
	if e.drag != nil || e.doc.Revision() != revision+1 || e.position() == position || e.lab != l {
		t.Fatal("drag did not commit exactly once")
	}
	e.shortcut(ctrl(platform.KeyZ))
	if e.position() != position || e.lab != nil || e.dock != original {
		t.Fatal("undo or layout restore failed")
	}
}

func TestMissionCameraAndSelection(t *testing.T) {
	e := playEditor(t)
	e.openMission(false)
	l := e.lab
	e.shortcut(key(platform.KeyDown))
	if e.selected != 1 || e.lab != l {
		t.Fatal("no selection navigation before results")
	}
	e.handle(core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse, Code: platform.MouseRight}, false, 600, 400)
	if e.navigation == nil {
		t.Fatal("camera input blocked")
	}
	e.shortcut(key(platform.KeyW))
	e.handle(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceMouse, Code: platform.MouseRight}, false, 10, 10)
	if e.navigation != nil || e.mode != selectTool || e.lab != l {
		t.Fatal("camera release or shortcut interception")
	}
	e.handlePress(press{event: core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse}, shift: true, x: 320, y: 210})
	if e.box == nil {
		t.Fatal("shift drag did not start marquee")
	}
	e.handle(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceMouse}, false, 1100, 650)
	if e.box != nil || len(e.extra) == 0 || e.lab != l {
		t.Fatal("marquee did not select multiple")
	}
	e.selectRow(0, false, false)
	e.shortcut(ctrl(platform.KeyK))
	e.handle(core.InputEvent{Kind: core.InputFocus}, false, 0, 0)
	if l.focus {
		t.Fatal("goal retained keyboard capture after focus loss")
	}
	e.queuePick(610, 475, true, false)
	if _, err := e.proposalTarget(); err == nil {
		t.Fatal("proposal raced queued selection")
	}
	e.applyPick(e.pendingPick, e.rows[1].id)
	if e.selected != 1 || !e.marked(0) {
		t.Fatal("ctrl selection lost")
	}
	e.selectRow(1, false, false)
	l.plan = proposal.Plan{Alternatives: []proposal.Alternative{{Title: "Draft"}}}
	e.handle(core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse, Code: platform.MouseRight}, false, 600, 400)
	e.handle(core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse}, false, 600, 400)
	if e.viewportGesture() || e.pendingPick != nil || e.selected != 1 {
		t.Fatal("review passed input to live scene")
	}
}

func TestMissionPlayAndRestore(t *testing.T) {
	e := playEditor(t)
	if err := e.nextRoom(); err != nil {
		t.Fatal(err)
	}
	e.selectRow(1, false, false)
	dock := ui.Dock{Left: 2500, Right: 2100, Bottom: 1700}
	e.dock = dock
	e.openMission(false)
	e.shortcut(key(platform.KeyF1 + 4))
	if e.play == nil || e.lab != nil || e.dock != dock {
		t.Fatal("play did not take over", e.status)
	}
	e.shortcut(chord{platform.KeyF1 + 4, false, true})
	if e.play != nil {
		t.Fatal("stop failed")
	}
	restored := launchWorkspace(t, e.root, true)
	restored.openMission(false)
	if restored.lab == nil || restored.file != e.file || restored.rows[restored.selected].id != e.rows[e.selected].id {
		t.Fatal("lost active room or selection")
	}
	restored.shortcut(key(platform.KeyEscape))
	if restored.dock != dock {
		t.Fatal("agent layout replaced manual dock")
	}
}

func TestMissionRestoreKeepsMaterialFocus(t *testing.T) {
	root := materialProject(t)
	e := launchWorkspace(t, root, false)
	e.shortcut(ctrl(platform.KeyM))
	if e.mat == nil {
		t.Fatal(e.status)
	}
	if err := e.saveWorkspace(); err != nil {
		t.Fatal(err)
	}
	restored := launchWorkspace(t, root, true)
	restored.openMission(false)
	if restored.mat == nil || restored.lab != nil {
		t.Fatal("workspace obscured restored material")
	}
}
