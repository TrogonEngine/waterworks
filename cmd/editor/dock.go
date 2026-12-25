package main

import (
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/ui"
)

type split uint8

const (
	leftSplit split = iota + 1
	rightSplit
	bottomSplit
	tabDrag
)

type dockDrag struct {
	part   split
	before ui.Dock
	first  bool
}

func (e *editor) cancelDock() {
	if e.split.part != 0 {
		e.dock = e.split.before
		e.split = dockDrag{}
		e.layer = nil
	}
}

func (e *editor) dockInput(kind core.InputKind, x, y int) bool {
	w, h := e.width, e.height
	if w < 1 || h < 1 {
		return false
	}
	l, r, b := e.dock.Sizes(w, h)
	if kind == core.InputPress {
		near := func(v int) bool { return v >= -4 && v <= 4 }
		e.split = dockDrag{before: e.dock}
		switch {
		case y < ui.EditorTop:
			return false
		case near(y - h + b):
			e.split.part = bottomSplit
		case y >= h-b:
			if y < h-b+40 && x >= 0 && x < 2*ui.DockTabWidth {
				e.browser.open = false
				e.split.part = tabDrag
				e.split.first = x < ui.DockTabWidth
				e.dock.SelectionTab = e.split.first == e.dock.SelectionFirst
			} else if y < h-b+36 && x >= 2*ui.DockTabWidth && x < 3*ui.DockTabWidth {
				e.browser.open = true
				e.showAssets(0)
			} else if e.browser.open {
				e.assetClick(x, y-h+b)
			}
		case near(x - l):
			e.split.part = leftSplit
		case near(x - w + r):
			e.split.part = rightSplit
		default:
			return false
		}
	} else {
		switch e.split.part {
		case leftSplit:
			e.dock.Left = min(4000, max(1, (10000*x+w/2)/w))
		case rightSplit:
			e.dock.Right = min(4000, max(1, (10000*(w-x)+w/2)/w))
		case bottomSplit:
			e.dock.Bottom = min(5000, max(1, (10000*(h-y)+h/2)/h))
		case tabDrag:
			if x >= 0 && x < 2*ui.DockTabWidth && y >= h-b && y < h-b+40 {
				e.dock.SelectionFirst = (x < ui.DockTabWidth) == e.dock.SelectionTab
			}
		default:
			return false
		}
		if kind == core.InputRelease {
			e.split = dockDrag{}
			e.reveal()
		}
	}
	e.layer = nil
	return true
}
