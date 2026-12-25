package ui

import (
	"strconv"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/session"
)

const pageCount = 3
const pageLines = 6
const visibleLines = 3

func (m *Menu) ReadBook() Result {
	if m.screen != Play {
		return Result{}
	}
	m.open(Book)
	m.page, m.offset = 0, 0
	return Result{Command: session.Pause}
}

// ScrollBook accumulates fractional line deltas between fixed ticks.
// Discard overscroll so reversing direction responds immediately.
func (m *Menu) ScrollBook(dy float32) {
	if m.screen != Book || dy == 0 || dy != dy {
		return
	}
	const limit = pageLines - visibleLines
	m.scroll += min(float32(limit), max(-float32(limit), dy))
	lines := int(m.scroll)
	m.scroll -= float32(lines)
	m.offset = min(limit, max(0, m.offset+lines))
	if m.offset == 0 && m.scroll < 0 || m.offset == limit && m.scroll > 0 {
		m.scroll = 0
	}
}

func (m *Menu) bookPanel(c Translator) ui.Panel {
	translate := func(k string) string { return c.Format("book."+k, 0, nil) }
	page := strconv.Itoa(m.page + 1)
	p := ui.Panel{Document: ui.Document{Offset: m.offset, Total: pageLines, Visible: visibleLines}, Title: translate("title"), Subtitle: c.Format("book.controls", m.page+1, map[string]string{"pages": strconv.Itoa(pageCount)}), Focus: -1}
	for i := range visibleLines {
		k := page + "." + strconv.Itoa(m.offset+i+1)
		p.Add(ui.Item{Key: "book." + k, Text: translate(k), Kind: ui.Label, Disabled: true})
	}
	for i, k := range []string{"previous", "next", "close"} {
		p.Add(ui.Item{Key: "book." + k, Text: translate(k), Kind: ui.Button, Disabled: i == 0 && m.page == 0 || i == 1 && m.page == pageCount-1})
	}
	return p
}

func (m *Menu) read(next core.Action, bindings *core.ActionMap, click int, activate bool) Result {
	if click == visibleLines+2 || activate && m.page == pageCount-1 {
		m.open(Play)
		return Result{Command: session.Resume}
	}
	if next != 0 {
		m.scroll = 0
	}
	page := m.page
	switch {
	case click == visibleLines || next == bindings.Action("menu.left"):
		page = max(0, page-1)
	case click == visibleLines+1 || activate || next == bindings.Action("menu.right"):
		page = min(pageCount-1, page+1)
	case next == bindings.Action("menu.down"):
		m.offset = min(pageLines-visibleLines, m.offset+1)
	case next == bindings.Action("menu.up"):
		m.offset = max(0, m.offset-1)
	}
	if page != m.page {
		m.page, m.offset, m.scroll = page, 0, 0
	}
	return Result{}
}
