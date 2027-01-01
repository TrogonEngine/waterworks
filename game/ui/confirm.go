package ui

import (
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/settings"
)

type confirmation uint8

const (
	confirmNew   confirmation = iota // a new game replaces the save
	confirmQuit                      // leave a game in progress
	confirmSwap                      // a button already has an action
	confirmVideo                     // keep the video changes
)

// ask opens a question over the current screen and returns there after.
func (m *Menu) ask(q confirmation, p *settings.Preferences) {
	l := m.list(p)
	from, key := m.screen, l.rows[min(m.focus, max(0, l.count-1))].key
	m.from, m.fromRow, m.question = from, key, q
	m.open(Confirm)
	if q == confirmNew {
		m.focus = 1 // the destructive answer is never the default
	}
}

func (m *Menu) confirmList(l *list) {
	switch m.question {
	case confirmNew:
		l.title, l.subtitle = "confirm.new", "confirm.new.text"
		l.button("confirm.new.yes", "confirm.cancel")
	case confirmQuit:
		l.title = "confirm.quit"
		l.button("confirm.quit.save", "confirm.quit.discard", "confirm.cancel")
	case confirmSwap:
		l.title, l.subtitle = "confirm.swap", "confirm.swap.text"
		l.button("confirm.swap.yes", "confirm.cancel")
	case confirmVideo:
		l.title = "confirm.video"
		l.add(row{key: "confirm.video.keep", kind: ui.Button})
		l.add(row{key: "confirm.video.revert", kind: ui.Button})
	}
}

func (m *Menu) answer(key string, p *settings.Preferences) Result {
	switch key {
	case "confirm.new.yes":
		m.open(Play)
		return Result{Start: true}
	case "confirm.quit.save":
		return Result{Quit: true}
	case "confirm.quit.discard":
		return Result{Quit: true, Discard: true}
	case "confirm.swap.yes":
		screen, row := m.from, m.fromRow
		if err := p.Bindings.Bind(m.action, m.taken); err != nil {
			return Result{}
		}
		m.show(screen, row, p)
		return Result{Changed: true, Rebound: true}
	case "confirm.video.keep":
		m.trial = false
		m.screen = m.from // leave by the page the question came from
		m.leave(p)
		return Result{Changed: true}
	case "confirm.video.revert":
		return m.revert(p)
	}
	m.show(m.from, m.fromRow, p)
	return Result{}
}
