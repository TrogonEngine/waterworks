package ui

import (
	"github.com/trogonengine/trogon/core/contracts/ui"
)

// creditLines is how many lines of the credits show at once.
const creditLines = 8

// creditTicks is the automatic scrolling pace. Up and down take over for
// a few seconds.
const creditTicks, creditPause = 50, 240

func (m *Menu) creditsPanel(c Translator) ui.Panel {
	p := ui.Panel{Title: c.Format("menu.credits", 0, nil), Focus: creditLines}
	for i := range creditLines {
		text := " "
		if j := m.offset + i; j < len(m.Licences) {
			text = m.Licences[j]
		}
		p.Add(ui.Item{Key: "credits.line", Kind: ui.Label, Text: text, Disabled: true})
	}
	p.Add(ui.Item{Key: "settings.back", Kind: ui.Button, Text: c.Format("settings.back", 0, nil)})
	return p
}

func (m *Menu) scrollCredits(up, down bool, tick uint64) {
	last := max(0, len(m.Licences)-creditLines)
	switch {
	case up:
		m.offset = max(0, m.offset-1)
		m.repeatCredits = tick + creditPause
	case down:
		m.offset = min(last, m.offset+1)
		m.repeatCredits = tick + creditPause
	case tick >= m.repeatCredits:
		if m.offset < last {
			m.offset++
		}
		m.repeatCredits = tick + creditTicks
	}
}
