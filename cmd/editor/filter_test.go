package main

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
)

// The hierarchy filter lists matching names only, maps clicks to the
// listed rows, swallows tool shortcuts while typing and clears on Escape.
func TestHierarchyFilter(t *testing.T) {
	e, _ := newTestEditor(t)
	e.width, e.height = 1440, 900
	total, mode := e.rowCount(), e.mode
	if total < 3 {
		t.Fatal("fixture rows", total)
	}
	pick := e.rows[len(e.rows)-1].name
	word := strings.ToUpper(pick[:min(len(pick), 4)])
	p0 := e.packet()
	c := p0.Controls()
	if c.Filter.Empty() || !e.chromeClick(core.InputPress, c.Filter.Min.X+8, c.Filter.Min.Y+8) || !e.filterFocus {
		t.Fatal("filter did not take focus", c.Filter)
	}
	for _, r := range word {
		e.handle(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyW}, false, 0, 0)
		e.handle(core.InputEvent{Kind: core.InputText, X: float32(r)}, false, 0, 0)
	}
	if e.filter != word || e.mode != mode {
		t.Fatalf("filter %q, mode %v", e.filter, e.mode)
	}
	p := e.packet()
	if p.Filter != word || !p.FilterFocus || len(p.Rows) == 0 || len(p.Rows) >= total {
		t.Fatal("filtered rows", p.Rows)
	}
	for _, name := range p.Rows {
		if !strings.Contains(strings.ToLower(name), strings.ToLower(word)) {
			t.Fatal("row does not match", name)
		}
	}
	// A click on the last listed row selects that entity.
	last := len(p.Rows) - 1
	e.handle(core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse}, false, 60, float32(ui.HierarchyFirst+last*ui.EditorRow+10))
	e.handle(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceMouse}, false, 60, float32(ui.HierarchyFirst+last*ui.EditorRow+10))
	if e.filterFocus || e.rows[e.selected].name != strings.TrimPrefix(p.Rows[last], "[H] ") {
		t.Fatal("selected", e.rows[e.selected].name, "want", p.Rows[last])
	}
	if e.doc.Revision() != 0 {
		t.Fatal("filter edited the document")
	}
	e.chromeClick(core.InputPress, c.Filter.Min.X+8, c.Filter.Min.Y+8)
	e.shortcut(key(platform.KeyBackspace))
	if e.filter != word[:len(word)-1] {
		t.Fatal("backspace", e.filter)
	}
	e.shortcut(key(platform.KeyEscape))
	if e.filter != "" || e.filterFocus || e.rowCount() != total {
		t.Fatal("escape", e.filter, e.rowCount())
	}
	e.setFilter("no entity is called this")
	if e.rowCount() != 0 || e.primaryRow() != -1 || len(e.packet().Rows) != 0 {
		t.Fatal("no matches")
	}
}
