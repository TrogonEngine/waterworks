package main

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/trogon/editor/merge"
)

type conflictView struct {
	docs    []*document.Document
	choices map[*document.Document]document.Resolution
	current *document.Conflict
	index   int
}

func (e *editor) showConflict(err error, all bool) {
	var c *document.Conflict
	if !errors.As(err, &c) {
		return
	}
	docs := []*document.Document{e.doc}
	if all {
		docs = e.sceneDocuments()
	}
	e.conflict = &conflictView{docs: docs, choices: make(map[*document.Document]document.Resolution), current: c}
}

func describe(v jsontext.Value) string {
	if len(v) == 0 {
		return "(absent)"
	}
	return strings.Join(strings.Fields(string(v)), " ")
}

func (v *conflictView) packet() *ui.ConflictPanel {
	c := v.current
	f := c.Fields[v.index]
	return &ui.ConflictPanel{Document: c.Document.World().Name(), Index: v.index + 1, Count: len(c.Fields), Path: f.Path, Reason: f.Reason, Base: describe(f.Base), Ours: describe(f.Ours), Theirs: describe(f.Theirs)}
}

func (e *editor) conflictKey(k chord) {
	e.layer = nil
	v := e.conflict
	c := v.current
	f := c.Fields[v.index]
	switch k.key {
	case platform.KeyEscape:
		e.conflict = nil
		e.status = "Merge cancelled"
		return
	case platform.KeyLeft, platform.KeyRight:
		side := merge.Ours
		if k.key == platform.KeyRight {
			side = merge.Theirs
		}
		c.Resolution.Choices[f.Path] = side
		if v.index+1 < len(c.Fields) {
			v.index++
			return
		}
	default:
		return
	}
	v.choices[c.Document] = c.Resolution
	err := document.SaveResolved(v.docs, v.choices)
	var next *document.Conflict
	if errors.As(err, &next) {
		v.current, v.index = next, 0
		e.status = next.Error()
		return
	}
	e.conflict = nil
	if err != nil {
		e.status = err.Error()
		return
	}
	e.status = fmt.Sprintf("Merged and saved    /    %s", c.Document.World().Name())
	e.refresh()
}
