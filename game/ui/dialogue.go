package ui

import (
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/session"
)

// ShowDialogue opens a single, non-branching speech cue. The session
// consumes it only when BeginDialogue reaches the simulation.
func (m *Menu) ShowDialogue(line session.TenderLine) Result {
	if m.screen != Play || (line != session.TenderGreeting && line != session.TenderCode) {
		return Result{}
	}
	m.open(Dialogue)
	m.line = line
	m.focus = 1
	if line == session.TenderCode {
		m.focus = 2
	}
	return Result{Command: session.BeginDialogue}
}

func (m *Menu) dialoguePanel(c Translator) ui.Panel {
	p := ui.Panel{Title: c.Format("dialogue.tender", 0, nil), Focus: m.focus}
	add := func(key string, kind ui.Kind) {
		p.Add(ui.Item{Key: key, Kind: kind, Disabled: true, Text: c.Format(key, 0, nil)})
	}
	if m.line == session.TenderGreeting {
		add("dialogue.greeting", ui.RichText)
	} else {
		add("dialogue.sample", ui.RichText)
		add("hud.store", ui.Label)
	}
	const key = "dialogue.continue"
	p.Add(ui.Item{Key: key, Kind: ui.Button, Text: c.Format(key, 0, map[string]string{"key": "Enter / A"})})
	return p
}
