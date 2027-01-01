package ui

import (
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/settings"
)

func (m *Menu) label(b input.Button) string {
	if !b.Bound() {
		return "—"
	}
	if m.Label != nil {
		if s := m.Label(b); s != "" {
			return s
		}
	}
	return input.ButtonLabel(nil, b)
}

func (m *Menu) actionName(c Translator, action int) string {
	return c.Format("action."+input.ActionNames()[action], 0, nil)
}

func (m *Menu) bindingList(l *list, p *settings.Preferences) {
	names := input.ActionNames()
	add := func(i int, b input.Button) {
		l.add(row{key: "bind." + names[i], kind: ui.Button, arg: "key", argValue: m.label(b)})
	}
	if m.screen == Pads {
		l.title = "controls.pads"
		for _, i := range input.PadActions() {
			add(i, p.Bindings.Pads[i])
		}
	} else {
		l.title = "controls.keys"
		for i := range names {
			add(i, p.Bindings.Keys[i])
		}
	}
	l.button("controls.reset", "settings.back")
}

func (m *Menu) bind(key string, p *settings.Preferences) Result {
	m.pads = m.screen == Pads
	if key == "controls.reset" {
		defaults, old := input.DefaultBindings(), p.Bindings
		if m.pads {
			p.Bindings.Pads = defaults.Pads
		} else {
			p.Bindings.Keys = defaults.Keys
		}
		changed := p.Bindings != old
		return Result{Changed: changed, Rebound: changed}
	}
	for i, name := range input.ActionNames() {
		if key == "bind."+name {
			m.action, m.reserved = i, false
			m.from, m.fromRow = m.screen, key
			m.open(Rebind)
		}
	}
	return Result{}
}

// Capture offers the buttons pressed this tick to the rebind prompt. Call
// it before Tick while the prompt was already open. Escape cancels, Start
// cancels on a pad, and neither can be bound.
func (m *Menu) Capture(in *core.InputSnapshot, p *settings.Preferences) Result {
	if m.screen != Rebind {
		return Result{}
	}
	for _, e := range in.Events() {
		if e.Kind != core.InputPress || !in.Pressed(e.Device, e.Code) {
			continue
		}
		b := input.Button{Device: e.Device, Code: e.Code}
		if b.Cancels() {
			m.show(m.from, m.fromRow, p)
			return Result{}
		}
		if m.pads != (e.Device == core.DeviceGamepad) {
			continue // the other column's device
		}
		if b.Reserved() {
			m.reserved = true
			continue
		}
		if other, ok := p.Bindings.Conflict(m.action, b); ok {
			m.other, m.taken = other, b
			m.question = confirmSwap
			m.open(Confirm)
			return Result{}
		}
		old := p.Bindings
		if p.Bindings.Bind(m.action, b) != nil {
			continue
		}
		m.show(m.from, m.fromRow, p)
		m.swallow = true
		changed := p.Bindings != old
		return Result{Changed: changed, Rebound: changed}
	}
	return Result{}
}
