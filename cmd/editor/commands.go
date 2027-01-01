package main

import (
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/extension"
)

type chord struct {
	key         uint16
	ctrl, shift bool
}
type command struct {
	id, group, label string
	binding          chord
}

func key(k uint16) chord  { return chord{key: k} }
func ctrl(k uint16) chord { return chord{key: k, ctrl: true} }

var commands = []command{
	{"file.save", "File", "Save", ctrl(platform.KeyS)},
	{"file.open", "File", openScene, ctrl(platform.KeyO)},
	{"file.copy", "File", "Save a copy", chord{platform.KeyS, true, true}},
	{"file.material", "File", "Edit material", ctrl(platform.KeyM)},
	{"file.recoverAsset", "File", "Recover moved asset", chord{platform.KeyM, true, true}},
	{"file.saveAll", "File", "Save scenes and prefabs", chord{platform.KeyA, true, true}},
	{"room.new", "File", "New room", ctrl(platform.KeyN)},
	{"room.unload", "File", "Unload room", ctrl(platform.KeyU)},
	{"room.earlier", "File", "Move room earlier", ctrl(platform.KeyPageUp)},
	{"room.later", "File", "Move room later", ctrl(platform.KeyPageDown)},
	{"file.room", "File", "Next room", ctrl(platform.KeyTab)},
	{"edit.undo", "Edit", "Undo", ctrl(platform.KeyZ)},
	{"edit.redo", "Edit", "Redo", ctrl(platform.KeyY)},
	{"edit.addBlock", "Edit", "Add block", chord{platform.KeyN, true, true}},
	{"edit.copy", "Edit", "Copy selection", ctrl(platform.KeyC)},
	{"edit.paste", "Edit", "Paste selection", ctrl(platform.KeyV)},
	{"edit.move", "Edit", "Move to room", ctrl(platform.KeyJ)},
	{"edit.tint", "Edit", "Tint bottle", ctrl(platform.KeyT)},
	{"edit.revert", "Edit", "Revert bottle tint", chord{platform.KeyT, true, true}},
	{"edit.lightAdd", "Edit", "Add light", ctrl(platform.KeyL)},
	{"edit.lightReset", "Edit", "Reset light", ctrl(platform.KeyR)},
	{"edit.lightRemove", "Edit", "Remove light", chord{platform.KeyL, true, true}},
	{"edit.lightCopy", "Edit", "Copy light", chord{platform.KeyC, true, true}},
	{"edit.transformCopy", "Edit", "Copy transform", chord{platform.KeyB, true, true}},
	{"edit.componentPaste", "Edit", "Paste component", chord{platform.KeyV, true, true}},
	{"edit.transformReset", "Edit", "Reset transform", chord{platform.KeyR, true, true}},
	{"edit.hide", "Edit", "Toggle visibility", key(platform.KeyH)},
	{"edit.next", "Edit", "Next entity", key(platform.KeyDown)},
	{"edit.previous", "Edit", "Previous entity", key(platform.KeyUp)},
	{"tools.select", "Tools", "Select", key(platform.KeyQ)},
	{"tools.translate", "Tools", "Move", key(platform.KeyW)},
	{"tools.rotate", "Tools", "Rotate", key(platform.KeyE)},
	{"tools.scale", "Tools", "Scale", key(platform.KeyR)},
	{"tools.space", "Tools", "Toggle local axes", key(platform.KeyX)},
	{"tools.axis", "Tools", "Next axis", key(platform.KeyTab)},
	{"tools.less", "Tools", "Nudge backward", key(platform.KeyLeft)},
	{"tools.more", "Tools", "Nudge forward", key(platform.KeyRight)},
	{"view.fields", "View", "Inspect fields", ctrl(platform.KeyI)},
	{"view.rooms", "View", "Toggle level hierarchy", ctrl(platform.KeyH)},
	{"view.focus", "View", "Frame selection", key(platform.KeyF)},
	{"view.left", "View", "Orbit left", key(platform.KeyA)},
	{"view.right", "View", "Orbit right", key(platform.KeyD)},
	{"view.in", "View", "Zoom in", key(platform.KeyPageUp)},
	{"view.out", "View", "Zoom out", key(platform.KeyPageDown)},
	{"view.agents", "View", "Agent workspace", ctrl(platform.KeyK)},
	{"view.playtests", "View", "Playtest lab", ctrl(platform.KeyG)},
	{"view.palette", "View", "Command palette", chord{platform.KeyP, true, true}},
	{"play.start", "Play", "Play scene", key(platform.KeyF1 + 4)},
	{"play.stop", "Play", "Stop", chord{platform.KeyF1 + 4, false, true}},
	{"play.toggle", "Play", "Pause or resume", key(platform.KeyF1 + 5)},
	{"play.keep", "Play", "Keep spawned entities", chord{platform.KeyK, true, true}},
	{"play.eject", "Play", "Toggle eject", key(platform.KeyF1 + 7)},
	{"play.pause", "Play", "Pause", key(platform.KeyEscape)},
}

// Commands that plugins register appear in the command palette after the
// built-in ones. They have no shortcut and no menu tab.
const extensions = "Extensions"

func (e *editor) registered() []command {
	var out []command
	for _, c := range extension.Commands(e.doc.World().App()).List() {
		out = append(out, command{id: c.ID, group: extensions, label: c.Label})
	}
	return out
}

func (c chord) String() string {
	var s string
	if c.ctrl {
		s = "Ctrl+"
	}
	if c.shift {
		s += "Shift+"
	}
	switch {
	case c.key >= platform.KeyA && c.key <= platform.KeyZ:
		return s + string(rune('A'+c.key-platform.KeyA))
	case c.key >= platform.KeyF1 && c.key < platform.KeyF1+12:
		return fmt.Sprintf("%sF%d", s, c.key-platform.KeyF1+1)
	}
	return s + map[uint16]string{platform.KeyEscape: "Esc", platform.KeyTab: "Tab", platform.KeyLeft: "Left", platform.KeyRight: "Right", platform.KeyUp: "Up", platform.KeyDown: "Down", platform.KeyPageUp: "PgUp", platform.KeyPageDown: "PgDn"}[c.key]
}

type menuState struct {
	group, query string
	files        []string
	selected     int
}

const palette = "Commands"

func (e *editor) enabled(c command) bool {
	p := e.play
	if c.group == extensions {
		return p == nil
	}
	switch c.id {
	case "edit.addBlock":
		return p == nil
	case "edit.move":
		return p == nil && len(e.rows) > 0
	case "edit.hide", "edit.next", "edit.previous", "view.focus", "tools.less", "tools.more":
		return len(e.rows) > 0 && (p == nil || p.ejected)
	case "edit.transformReset":
		return len(e.rows) > 0 && (p == nil || p.ejected)
	case "edit.transformCopy":
		return len(e.rows) > 0 && len(e.extra) == 0 && (p == nil || p.ejected)
	case "edit.lightAdd", "edit.lightReset", "edit.lightRemove", "edit.lightCopy", "edit.componentPaste":
		if c.id == "edit.lightCopy" && len(e.extra) > 0 {
			return false
		}
		if c.id == "edit.componentPaste" {
			switch e.componentClip.Component() {
			case world.TransformComponentID:
				return len(e.rows) > 0 && (p == nil || p.ejected)
			case gfx.SceneLightComponentID:
			default:
				return false
			}
		}
		if p != nil && !p.ejected || len(e.rows) == 0 {
			return false
		}
		st, _ := world.StoreOf(e.doc.World())
		check := func(id uuid.UUID) bool {
			obj, ok := st.Lookup(id)
			return ok && st.Has(obj, gfx.SceneLightComponentID) != (c.id == "edit.lightAdd") && !e.doc.IsInstance(id)
		}
		if !check(e.rows[e.selected].id) {
			return false
		}
		for id := range e.extra {
			if !check(id) {
				return false
			}
		}
		return true
	case "edit.tint", "edit.revert":
		return (p == nil || p.ejected) && len(e.rows) > 0 && e.rows[e.selected].bottle && (c.id != "edit.revert" || e.doc.IsInstance(e.rows[e.selected].id))
	case "edit.copy":
		return len(e.rows) > 0 && (p == nil || p.ejected)
	case "edit.paste":
		return !e.clipboard.Empty() && (p == nil || p.ejected)
	case "view.fields":
		return p == nil && len(e.rows) > 0
	case "view.playtests", "view.agents":
		return p == nil
	case "view.palette":
		return true
	case "file.recoverAsset":
		return p == nil && e.browser.done == nil && len(e.browser.page.history) > 0
	case "file.material":
		return p == nil && len(e.rows) > 0 && e.rows[e.selected].mesh
	case "room.unload", "room.earlier", "room.later":
		return p == nil && e.level != "" && e.file != e.level
	case "room.new", "file.saveAll", "view.rooms", "file.open", "file.copy", "file.room", "play.start":
		return p == nil
	case "play.keep":
		return p != nil && p.ejected && p.failure == nil && len(p.selected) > 0
	case "play.stop":
		return p != nil
	case "play.toggle", "play.pause", "play.eject":
		return p != nil && p.failure == nil
	}
	return p == nil || p.ejected
}
func (e *editor) options() []command {
	if e.menu.picking() {
		return e.menu.sceneOptions()
	}
	var out []command
	for _, c := range append(slices.Clip(commands), e.registered()...) {
		if c.group == e.menu.group || e.menu.group == palette && strings.Contains(strings.ToLower(c.group+" "+c.label), e.menu.query) {
			out = append(out, c)
		}
	}
	return out
}
func (e *editor) menuPacket() ui.CommandMenu {
	m := ui.CommandMenu{Width: min(e.width, ui.MenuWidth)}
	for _, c := range commands {
		if len(m.Groups) == 0 || m.Groups[len(m.Groups)-1] != c.group {
			if e.menu.group == c.group {
				m.X = min(ui.MenuStart+len(m.Groups)*ui.MenuTab, e.width-m.Width)
			}
			m.Groups = append(m.Groups, c.group)
		}
	}
	if e.menu.group == "" {
		return m
	}
	m.Title = e.menu.group
	if m.Title == palette || e.menu.picking() {
		m.Title += "    /    " + e.menu.query + "_"
		m.X = (e.width - m.Width) / 2
	}
	list := e.options()
	n := max(1, (e.height-ui.EditorTop)/ui.EditorRow-1)
	first := max(0, e.menu.selected-n+1)
	m.Selected = e.menu.selected - first
	for _, c := range list[first:min(first+n, len(list))] {
		m.Items = append(m.Items, ui.CommandItem{Label: c.label, Shortcut: c.binding.String(), Disabled: !e.enabled(c)})
	}
	return m
}
func (e *editor) clickMenu(x, y int) bool {
	m := e.menuPacket()
	if !e.menu.picking() && y < ui.EditorTop && x >= ui.MenuStart && x < ui.MenuStart+len(m.Groups)*ui.MenuTab {
		group := m.Groups[(x-ui.MenuStart)/ui.MenuTab]
		if e.menu.group == group {
			group = ""
		}
		e.menu = menuState{group: group}
		e.layer = nil
		return true
	}
	if m.Title == "" {
		return false
	}
	i := (y-ui.EditorTop)/ui.EditorRow - 1
	if x >= m.X && x < m.X+m.Width && i >= 0 && i < len(m.Items) {
		e.execute(e.options()[e.menu.selected-m.Selected+i])
	} else {
		e.menu = menuState{}
		e.layer = nil
	}
	return true
}
func (e *editor) shortcut(k chord) {
	if e.lab != nil && !e.viewportGesture() {
		e.labKey(k)
		return
	}
	e.rowDrag = nil
	if e.play != nil && k == ctrl(platform.KeyK) {
		k.shift = true
	}
	if e.filterFocus && e.checkout == nil && e.conflict == nil && len(e.reports) == 0 {
		e.filterInput(k)
		return
	}
	if e.checkout != nil {
		e.checkoutKey(k)
		return
	}
	if e.conflict != nil {
		e.conflictKey(k)
		return
	}
	if len(e.reports) > 0 {
		if k.key == platform.KeyEscape || k.key == platform.KeyEnter {
			e.reports = e.reports[1:]
			e.layer = nil
		}
		return
	}
	if e.box != nil {
		if k.key == platform.KeyEscape {
			e.box = nil
			e.layer = nil
		}
		return
	}
	if e.navigation != nil {
		if k.key == platform.KeyEscape {
			e.endCamera()
		}
		return
	}
	if e.mat != nil {
		e.materialKey(k)
		return
	}
	if e.fields != nil {
		e.fieldKey(k)
		return
	}
	if e.number != nil {
		e.numberKey(k)
		return
	}
	if e.split.part != 0 {
		if k.key == platform.KeyEscape {
			e.cancelDock()
		}
		return
	}
	if e.menu.group != "" {
		e.layer = nil
		list := e.options()
		switch k.key {
		case platform.KeyEscape:
			e.menu = menuState{}
		case platform.KeyUp, platform.KeyDown:
			if len(list) > 0 {
				step := 1
				if k.key == platform.KeyUp {
					step = -1
				}
				e.menu.selected = (e.menu.selected + step + len(list)) % len(list)
			}
		case platform.KeyEnter:
			if len(list) > 0 {
				e.execute(list[e.menu.selected])
			}
		case platform.KeyBackspace:
			if n := len(e.menu.query); n > 0 {
				letters := []rune(e.menu.query)
				e.menu.query = string(letters[:len(letters)-1])
				e.menu.selected = 0
			}
		default:
			if e.menu.picking() {
				e.menu.typeName(k)
				return
			}
			if e.menu.group == palette && !k.ctrl && k.key >= platform.KeyA && k.key <= platform.KeyZ && len(e.menu.query) < 24 {
				e.menu.query += string(rune('a' + k.key - platform.KeyA))
				e.menu.selected = 0
			}
		}
		return
	}
	if k == (chord{platform.KeyZ, true, true}) {
		k = ctrl(platform.KeyY)
	}
	for _, c := range commands {
		if k == c.binding {
			e.execute(c)
			return
		}
	}
}
func (e *editor) execute(c command) {
	if !e.enabled(c) {
		return
	}
	e.layer = nil
	if e.menu.picking() {
		if err := e.chooseScene(c); err != nil {
			e.status = err.Error()
		}
		return
	}
	e.menu = menuState{}
	if c.group == extensions {
		ids := e.selectedIDs()
		err := extension.Commands(e.doc.World().App()).Run(c.id, extension.Context{Document: e.doc, Selection: ids})
		e.status = fmt.Sprintf("%s    /    %d selected", c.label, len(ids))
		e.refresh()
		if err != nil {
			e.status = err.Error()
		}
		return
	}
	// A save can begin before the next periodic checkpoint. Record the
	// whole session before the first document can be replaced.
	var checkpointErr error
	if len(e.opened) > 1 && (c.id == "file.save" || c.id == "file.saveAll") {
		checkpointErr = e.saveWorkspace()
	}
	var err error
	switch c.id {
	case "room.new":
		e.menu.group = newRoom
		return
	case "room.unload":
		err = e.unloadRoom()
		if err == nil {
			return
		}
	case "room.earlier", "room.later":
		delta := 1
		if c.id == "room.earlier" {
			delta = -1
		}
		err = e.reorderRoom(delta)
	case "edit.move":
		if err = e.movePicker(); err == nil {
			return
		}
	case "file.saveAll":
		err = e.saveAll()
		e.showConflict(err, true)
	case "file.open", "file.copy":
		if err = e.pickScene(c.id == "file.copy"); err == nil {
			return
		}
	case "view.fields":
		e.openFields()
		return
	case "view.agents":
		e.openMission(true)
		return
	case "view.playtests":
		e.openLab()
		return
	case "view.palette":
		e.menu.group = palette
		return
	case "play.start":
		err = e.startPlay()
	case "play.stop":
		err = e.stopPlay()
	case "play.toggle", "play.pause":
		e.play.paused = c.id == "play.pause" || !e.play.paused
		e.status = fmt.Sprintf("Paused    /    %t", e.play.paused)
	case "play.keep":
		err = e.keepPlay()
	case "play.eject":
		e.pendingPick = nil
		e.play.selected = nil
		e.play.ejected = !e.play.ejected
		if e.play.ejected {
			e.play.focus = e.play.sim.Position()
		}
		e.refresh()
		e.status = fmt.Sprintf("Ejected    /    %t", e.play.ejected)
	case "file.material":
		err = e.openMaterial()
		if err == nil {
			return
		}
	case "file.recoverAsset":
		e.recoverSidecar()
		return
	case "file.room":
		err = e.nextRoom()
	case "file.save":
		err = e.doc.Save()
		e.showConflict(err, false)
	case "edit.copy":
		e.clipboard, err = e.doc.Copy(e.selectedIDs())
	case "edit.addBlock":
		err = e.addBlock()
	case "edit.paste", "edit.undo", "edit.redo":
		activeWorld := e.doc.World()
		st, _ := world.StoreOf(activeWorld)
		before := st.Len()
		var ids map[uuid.UUID]uuid.UUID
		switch c.id {
		case "edit.paste":
			ids, err = e.doc.Paste(e.clipboard)
		case "edit.undo", "edit.redo":
			err = e.navigateScenes(c.id == "edit.redo")
			if e.doc.World() != activeWorld {
				if err != nil {
					e.status = err.Error()
				}
				return
			}
		}
		if st.Len() != before {
			if syncErr := e.syncRows(ids); syncErr != nil {
				e.status = syncErr.Error()
				return
			}
		}
	case "edit.tint", "edit.revert":
		ref := core.FieldRef{Entity: e.rows[e.selected].id, Component: gfx.MeshInstanceComponentID, Field: 3}
		if c.id == "edit.revert" {
			err = e.doc.Revert(ref)
		} else {
			st, _ := world.StoreOf(e.doc.World())
			obj, _ := st.Lookup(ref.Entity)
			before := st.Get(obj, ref.Component).(*gfx.MeshInstance).Color
			colors := [][4]float32{{1, .29, .04, 1}, {.12, .35, 1, 1}, {.74, .12, .69, 1}}
			n := 0
			for i, col := range colors {
				if col == before {
					n = (i + 1) % len(colors)
				}
			}
			err = e.doc.Edit(c.label, core.SetField(ref.Entity, ref.Component, ref.Field, core.Vec4Value(colors[n])))
		}
	case "edit.lightAdd", "edit.lightRemove":
		err = e.doc.SetLights(e.selectedIDs(), c.id == "edit.lightAdd")
	case "edit.transformCopy", "edit.lightCopy":
		component := world.TransformComponentID
		if c.id == "edit.lightCopy" {
			component = gfx.SceneLightComponentID
		}
		e.componentClip, err = e.doc.CopyComponent(e.rows[e.selected].id, component)
	case "edit.componentPaste":
		err = e.doc.PasteComponent(e.selectedIDs(), e.componentClip, c.label)
	case "edit.transformReset":
		err = e.doc.ResetTransforms(e.selectedIDs())
	case "edit.lightReset":
		err = e.doc.ResetLights(e.selectedIDs())
	case "edit.hide":
		e.toggleVisibility()
	case "view.focus":
		st, _ := world.StoreOf(e.doc.World())
		obj, _ := st.Lookup(e.rows[e.selected].id)
		e.focus = st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform).Position.Sub(vec{0, .85, 0})
		e.distance = 3
	case "edit.next":
		e.selectRow((e.selected+1)%len(e.rows), false, false)
	case "edit.previous":
		e.selectRow((e.selected+len(e.rows)-1)%len(e.rows), false, false)
	case "tools.axis":
		e.axis = (e.axis + 1) % 3
	case "tools.less", "tools.more":
		p := e.position()
		step := float32(.1)
		if c.id == "tools.less" {
			step = -step
		}
		p[e.axis] += step
		err = e.doc.Edit("Move "+e.rows[e.selected].name, core.SetField(e.rows[e.selected].id, world.TransformComponentID, 1, core.Vec3Value(p)))
	case "tools.select":
		e.mode = selectTool
	case "tools.translate":
		e.mode = translate
	case "tools.rotate":
		e.mode = rotate
	case "tools.scale":
		e.mode = scale
	case "tools.space":
		e.local = !e.local
	case "view.rooms":
		err = e.toggleHierarchy()
	case "view.left":
		e.angle -= .12
	case "view.right":
		e.angle += .12
	case "view.in":
		e.distance = max(2, e.distance-1)
	case "view.out":
		e.distance = min(45, e.distance+1)
	}
	if c.group != "Play" {
		e.status = c.label
		if len(e.rows) > 0 {
			e.status += "    /    " + e.rows[e.selected].name
		}
		if c.id == "file.save" {
			e.status = "Saved    /    " + e.file
		}
		e.refresh()
	}
	if err != nil {
		e.status = err.Error()
	}
	if checkpointErr != nil {
		e.status += "    /    Session checkpoint failed: " + checkpointErr.Error()
	}
}
