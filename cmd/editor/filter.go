package main

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/trogonengine/trogon/core/contracts/platform"
)

// The hierarchy filter narrows the listed rows to names containing the
// filter, ignoring case. Row indices everywhere else count filtered rows:
// rowCount, rowAt and primaryRow wrap the unfiltered allRows, allRowAt and
// allPrimary. Matches are cached until the filter, revision or row set
// changes. The filter never changes the document or the selection.
type filterCache struct {
	key     filterKey
	matches []int
}

type filterKey struct {
	filter          string
	revision        uint64
	total, inactive int
	file            string
}

const maxFilter = 64

func (e *editor) matches() []int {
	if e.filter == "" {
		return nil
	}
	key := filterKey{filter: e.filter, total: e.allRows(), inactive: len(e.hierarchy), file: e.file}
	if e.doc != nil {
		key.revision = e.doc.Revision()
	}
	if e.filterRows.key == key && e.filterRows.matches != nil {
		return e.filterRows.matches
	}
	want := strings.ToLower(e.filter)
	out := make([]int, 0, 16)
	for i := range key.total {
		if _, _, r := e.allRowAt(i); strings.Contains(strings.ToLower(r.name), want) {
			out = append(out, i)
		}
	}
	e.filterRows = filterCache{key, out}
	return out
}

func (e *editor) rowCount() int {
	if e.filter == "" {
		return e.allRows()
	}
	return len(e.matches())
}

func (e *editor) rowAt(index int) (string, int, entry) {
	if e.filter == "" {
		return e.allRowAt(index)
	}
	m := e.matches()
	if index < 0 || index >= len(m) {
		return "", -1, entry{}
	}
	return e.allRowAt(m[index])
}

// primaryRow is the primary selection's listed row, or -1 when it is
// filtered out or nothing is selected.
func (e *editor) primaryRow() int {
	n := e.allPrimary()
	if e.filter == "" || n < 0 {
		return n
	}
	i, ok := slices.BinarySearch(e.matches(), n)
	if !ok {
		return -1
	}
	return i
}

func (e *editor) setFilter(s string) {
	e.filter = s
	e.filterRows = filterCache{}
	e.scroll = 0
	e.reveal()
	e.layer = nil
}

// filterKey edits the focused filter: Backspace deletes, Ctrl+A clears,
// Escape clears and leaves, Enter and Tab leave.
func (e *editor) filterInput(k chord) {
	switch {
	case k.key == platform.KeyEscape:
		e.filterFocus = false
		e.setFilter("")
	case k.key == platform.KeyEnter || k.key == platform.KeyNumpadEnter || k.key == platform.KeyTab:
		e.filterFocus = false
		e.layer = nil
	case k.key == platform.KeyBackspace && e.filter != "":
		_, n := utf8.DecodeLastRuneInString(e.filter)
		e.setFilter(e.filter[:len(e.filter)-n])
	case k.ctrl && k.key == platform.KeyA:
		e.setFilter("")
	}
}

func (e *editor) filterText(r rune) {
	if r < ' ' || r == utf8.RuneError || utf8.RuneCountInString(e.filter) >= maxFilter {
		return
	}
	e.setFilter(e.filter + string(r))
}
