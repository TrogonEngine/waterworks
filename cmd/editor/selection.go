package main

import (
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/ui"
)

func (e *editor) pageSize() int {
	_, _, b := e.dock.Sizes(e.width, e.height)
	return max(1, (e.height-b-ui.HierarchyFirst)/ui.EditorRow)
}
func (e *editor) first() int { return min(max(0, e.scroll), max(0, e.rowCount()-e.pageSize())) }

func (e *editor) reveal() {
	top := e.first()
	primary := e.primaryRow()
	if primary < 0 {
		e.scroll = top
		return
	}
	e.scroll = min(primary, max(top, primary-e.pageSize()+1))
}

func (e *editor) marked(i int) bool {
	return i >= 0 && i < len(e.rows) && (e.selected == i || e.extra[e.rows[i].id])
}

// The primary row drives the inspector. Additional rows are keyed by
// stable entity ID, independent of the virtualized list window.
func (e *editor) selectRow(i int, ctrl, shift bool) {
	if len(e.rows) == 0 {
		e.clearSelection()
		return
	}
	if i < 0 || i >= len(e.rows) {
		return
	}
	e.inspectorFirst = 0
	switch {
	case shift:
		if !ctrl || e.extra == nil {
			e.extra = map[uuid.UUID]bool{}
		}
		for j := min(e.anchor, i); j <= max(e.anchor, i); j++ {
			e.extra[e.rows[j].id] = true
		}
	case ctrl:
		if e.extra == nil {
			e.extra = map[uuid.UUID]bool{}
		}
		if e.extra[e.rows[i].id] {
			delete(e.extra, e.rows[i].id)
			return
		}
		if i == e.selected {
			for j, r := range e.rows {
				if e.extra[r.id] {
					i = j
					break
				}
			}
		} else {
			e.extra[e.rows[e.selected].id] = true
		}
		e.anchor = i
	default:
		e.extra = nil
		e.anchor = i
	}
	e.selected = i
	if l := e.lab; l != nil && l.mission {
		l.logEvent("Selected " + e.rows[i].name)
		l.notice = ""
	}
	delete(e.extra, e.rows[i].id)
	e.reveal()
}

func (e *editor) toggleVisibility() {
	if len(e.rows) == 0 {
		return
	}
	hide := !e.rows[e.selected].hidden
	for i := range e.rows {
		if e.marked(i) {
			e.rows[i].hidden = hide
		}
	}
}

func (e *editor) selectedIDs() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(e.extra)+1)
	for i, r := range e.rows {
		if e.marked(i) {
			ids = append(ids, r.id)
		}
	}
	return ids
}
