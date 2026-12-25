package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// Inactive rooms contribute rows but own no live viewport proxies. The
// active document always reads e.rows, including any uncommitted edits.
type roomRows struct {
	pending         []uuid.UUID
	updates         []entry
	previous        map[uuid.UUID]entry
	file            string
	rows            []entry
	cursor          int
	epoch, revision uint64
	complete        bool
}

func (e *editor) toggleHierarchy() error {
	if len(e.hierarchy) > 0 {
		e.hierarchy = nil
		e.reveal()
		return nil
	}
	b, err := e.levelSources()
	if err != nil {
		return err
	}
	list := []roomRows{{file: e.level}}
	found := e.level == e.file
	for _, name := range b.RoomFiles {
		file := filepath.Join(filepath.Dir(e.level), name)
		if _, err := e.roomDocument(file, b); err != nil {
			return err
		}
		list = append(list, roomRows{file: file})
		found = found || file == e.file
	}
	if !found {
		return fmt.Errorf("current scene is outside this level")
	}
	e.hierarchy = list
	e.reveal()
	return nil
}

func (e *editor) buildingHierarchy() bool {
	for i := range e.hierarchy {
		group := &e.hierarchy[i]
		if group.file == e.file {
			continue
		}
		d := e.opened[group.file]
		if !group.complete || group.epoch != d.World().Epoch() || group.revision != d.Revision() {
			return true
		}
	}
	return false
}

// Publish a room only when all its rows came from one world epoch and
// revision. Keep the previous selection visible when earlier rooms arrive.
func (e *editor) indexRooms() int {
	const budget = 2000
	copied := 0
	for i := range e.hierarchy {
		g := &e.hierarchy[i]
		if g.file == e.file {
			continue
		}
		d := e.opened[g.file]
		if g.epoch != d.World().Epoch() || (!g.complete && g.previous == nil && g.revision != d.Revision()) {
			*g = roomRows{file: g.file, epoch: d.World().Epoch(), revision: d.Revision()}
			d.HierarchyEvents()
			e.layer = nil
		} else if g.revision != d.Revision() {
			g.revision = d.Revision()
			changed := d.HierarchyEvents()
			if len(changed) == 0 {
				continue
			}
			// A second edit during a large delta invalidates only the
			// in-flight rows. Keep the untouched part of the sorted index.
			for _, id := range g.pending {
				changed[id] = true
			}
			prev := detachRows(&g.rows, changed)
			for id, r := range g.previous {
				prev[id] = r
			}
			g.previous = prev
			g.pending, g.updates = g.pending[:0], nil
			st, _ := world.StoreOf(d.World())
			for id := range changed {
				if obj, ok := st.Lookup(id); ok && st.Has(obj, world.TransformComponentID) {
					g.pending = append(g.pending, id)
				}
			}
			g.complete = false
			g.cursor = 0
			e.layer = nil
		}
	}
	// Retire every stale room before spending the copy budget. A large
	// earlier room can otherwise expose later rooms from a previous epoch.
	for i := range e.hierarchy {
		g := &e.hierarchy[i]
		if g.file == e.file || g.complete {
			continue
		}
		d := e.opened[g.file]
		s, _ := world.StoreOf(d.World())
		if g.previous != nil {
			for g.cursor < len(g.pending) && copied < budget {
				id := g.pending[g.cursor]
				obj, _ := s.Lookup(id)
				r := describeRow(s, obj)
				r.hidden = g.previous[id].hidden
				g.updates = append(g.updates, r)
				g.cursor++
				copied++
			}
			if g.cursor == len(g.pending) {
				g.rows = mergeRows(g.rows, g.updates)
				g.pending, g.updates, g.previous = nil, nil, nil
				g.complete = true
				e.reveal()
				e.layer = nil
			}
			if copied == budget {
				break
			}
			continue
		}
		for g.cursor < s.Len() && copied < budget {
			ent := s.At(g.cursor)
			if s.Has(ent, world.TransformComponentID) {
				g.rows = append(g.rows, describeRow(s, ent))
			}
			g.cursor++
			copied++
		}
		if g.cursor == s.Len() {
			slices.SortFunc(g.rows, compareRows)
			g.complete = true
			e.reveal()
			e.layer = nil
		}
		if copied == budget {
			break
		}
	}
	return copied
}

func (e *editor) switchHierarchy(next string, rows []entry) {
	found := false
	for i := range e.hierarchy {
		g := &e.hierarchy[i]
		if g.file == e.file {
			*g = roomRows{file: g.file, rows: e.rows}
			g.complete = true
			g.epoch, g.revision = e.doc.World().Epoch(), e.doc.Revision()
		}
		if g.file == next {
			found = true
			hidden := map[uuid.UUID]bool{}
			for _, r := range g.rows {
				if r.hidden {
					hidden[r.id] = true
				}
			}
			for id, r := range g.previous {
				if r.hidden {
					hidden[id] = true
				}
			}
			for j := range rows {
				rows[j].hidden = hidden[rows[j].id]
			}
			g.rows = nil
		}
	}
	if !found {
		e.hierarchy = nil
	}
}

func (e *editor) allRows() int {
	n := len(e.rows)
	for i := range e.hierarchy {
		g := &e.hierarchy[i]
		if g.file != e.file && g.complete {
			n += len(g.rows)
		}
	}
	return n
}
func (e *editor) allPrimary() int {
	if len(e.rows) == 0 {
		return -1
	}
	n := e.selected
	for i := range e.hierarchy {
		g := &e.hierarchy[i]
		if g.file == e.file {
			break
		}
		if g.complete {
			n += len(g.rows)
		}
	}
	return n
}
func (e *editor) allRowAt(index int) (string, int, entry) {
	if index < 0 || index >= e.allRows() {
		return "", -1, entry{}
	}
	for i := range e.hierarchy {
		g := &e.hierarchy[i]
		rows := g.rows
		if g.file == e.file {
			rows = e.rows
		} else if !g.complete {
			continue
		}
		if index < len(rows) {
			return g.file, index, rows[index]
		}
		index -= len(rows)
	}
	return e.file, index, e.rows[index]
}
func (e *editor) selectHierarchy(index int, ctrl, shift bool) error {
	file, j, row := e.rowAt(index)
	if j < 0 {
		return fmt.Errorf("no entity at hierarchy row %d", index)
	}
	if file != e.file {
		if e.play != nil || e.drag != nil {
			return fmt.Errorf("finish Play or dragging before switching rooms")
		}
		if err := e.doc.RetryJournal(); err != nil {
			return err
		}
		b, err := e.levelSources()
		if err != nil {
			return err
		}
		top := e.first()
		if err = e.activateRoom(file, b); err != nil {
			return err
		}
		e.scroll = top
		j = slices.IndexFunc(e.rows, func(r entry) bool { return r.id == row.id })
		if j < 0 {
			return fmt.Errorf("entity no longer exists")
		}
		ctrl, shift = false, false
	}
	e.selectRow(j, ctrl, shift)
	return nil
}

type hierarchyDrag struct {
	source   uuid.UUID
	revision uint64
	start    float32
}

func (e *editor) dragHierarchy(kind core.InputKind, x, y float32) {
	drag := e.rowDrag
	if drag == nil || len(e.rows) == 0 {
		e.rowDrag = nil
		return
	}
	if kind == core.InputRelease {
		e.rowDrag = nil
	}
	if kind != core.InputPointer && kind != core.InputRelease {
		return
	}
	if e.filter != "" || y-drag.start < 5 && drag.start-y < 5 {
		return
	}
	left, _, bottom := e.dock.Sizes(e.width, e.height)
	if x < 0 || x >= float32(left) || y < ui.HierarchyFirst || y >= float32(e.height-bottom) {
		return
	}
	i := e.first() + int(y-ui.HierarchyFirst)/ui.EditorRow
	if i >= e.rowCount() {
		return
	}
	file, _, target := e.rowAt(i)
	if target.id == drag.source {
		return
	}
	e.layer = nil
	if e.doc.Revision() != drag.revision || e.rows[e.selected].id != drag.source {
		e.rowDrag = nil
		e.status = "Selection changed"
		return
	}
	if file != e.file {
		e.status = "Move to " + file
		if kind == core.InputRelease {
			if err := e.moveSelection(filepath.Base(file), false); err != nil {
				e.status = err.Error()
			}
		}
		return
	}
	e.status = "Parent under " + target.name
	if kind == core.InputRelease {
		warnings, err := e.doc.Reparent([]uuid.UUID{drag.source}, target.id)
		if err != nil {
			e.status = err.Error()
			return
		}
		e.status = "Parented under " + target.name
		if len(warnings) > 0 {
			e.status = fmt.Sprintf("%s %.6g", warnings[0].Code, warnings[0].Size)
		}
		e.refresh()
	}
}

// A bottle label includes its shelf and rack. Keep those dependencies
// with the row so a parent edit doesn't require walking the world.
func detachRows(rows *[]entry, changed map[uuid.UUID]bool) map[uuid.UUID]entry {
	old := make(map[uuid.UUID]entry, len(changed))
	*rows = slices.DeleteFunc(*rows, func(r entry) bool {
		if changed[r.id] || (r.bottle && (changed[r.labelParents[0]] || changed[r.labelParents[1]])) {
			old[r.id] = r
			return true
		}
		return false
	})
	for id := range old {
		changed[id] = true
	}
	return old
}

// Merge backwards into the existing buffer. Only updated rows are sorted.
func mergeRows(rows, updates []entry) []entry {
	slices.SortFunc(updates, compareRows)
	i, j := len(rows), len(updates)
	rows = slices.Grow(rows, j)[:i+j]
	for j > 0 {
		if i > 0 && compareRows(rows[i-1], updates[j-1]) > 0 {
			rows[i+j-1] = rows[i-1]
			i--
		} else {
			rows[i+j-1] = updates[j-1]
			j--
		}
	}
	return rows
}
