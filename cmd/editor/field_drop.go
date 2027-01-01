package main

import (
	"image"
	"slices"

	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/editor/browser"
)

// Capture the card itself, never its index in a changing browser page.
// Keep the original row selection so hovering cannot scroll the drop target.
type fieldDrop struct {
	item  browser.Item
	hover int
}

func (e *editor) beginFieldDrop(pt image.Point) bool {
	p := e.fields
	if !e.browser.open || p.back != nil || p.history != nil || p.flags != nil || p.array != nil {
		return false
	}
	_, _, bottom := e.dock.Sizes(e.width, e.height)
	i := (pt.X - 6) / ui.AssetCardWidth
	if i < 0 || i >= min(len(e.browser.page.items), ui.AssetColumns(e.width)) {
		return false
	}
	at := image.Pt(i*ui.AssetCardWidth+6, e.height-bottom+38)
	if !pt.In(image.Rect(0, 0, ui.AssetCardWidth-4, 48).Add(at)) {
		return false
	}
	p.drop = &fieldDrop{item: e.browser.page.items[i], hover: -1}
	p.message = ""
	e.layer = nil
	return true
}

func (d *fieldDrop) preview(page *ui.FieldPanel) {
	page.Doc = "Drag " + d.item.Path + " onto an asset reference    Esc cancels"
	if i := d.hover - page.First; i >= 0 && i < len(page.Rows) {
		page.Selected = i
		page.Doc = "Release to assign " + d.item.Path + "    Esc cancels"
		page.Rows[i].Value = d.item.Path
	}
}

func (e *editor) moveFieldDrop(pt image.Point, page *ui.FieldPanel, bounds image.Rectangle, release bool) {
	p := e.fields
	d := p.drop
	d.hover = -1
	p.message = ""
	e.layer = nil
	if release {
		p.drop = nil
	}
	dy := pt.Y - bounds.Min.Y - ui.FieldTop
	if !pt.In(bounds) || dy < 0 || dy/ui.EditorRow >= len(page.Rows) {
		return
	}
	i := page.First + dy/ui.EditorRow
	f := p.rows[i]
	choice, ok := assetChoice(f, d.item)
	if !ok {
		p.message = "Cannot assign " + d.item.Path + " to " + f.Label
		return
	}
	if !release {
		d.hover = i
		return
	}
	if !e.currentFields(p) {
		return
	}
	// The card may have been removed, moved or replaced during the drag.
	root, err := assetRoot(e.root)
	if err != nil {
		p.message = err.Error()
		return
	}
	defer root.Close()
	items, err := browser.List(root)
	if err != nil {
		p.message = err.Error()
		return
	}
	if !slices.Contains(items, d.item) {
		p.message = "Asset changed. Refresh Assets and try again."
		return
	}
	e.commitReference(p, f, choice)
}
