package main

import (
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/world"
)

func (e *editor) selectPlay(id uuid.UUID, add bool) {
	p := e.play
	st, _ := world.StoreOf(p.view)
	if !add {
		p.selected = nil
	}
	if p.original[id] {
		e.status = "Only spawned entities can be kept"
		e.layer = nil
		return
	}
	if _, ok := st.Lookup(id); ok {
		if i := slices.Index(p.selected, id); i < 0 {
			p.selected = append(p.selected, id)
		} else {
			p.selected = slices.Delete(p.selected, i, i+1)
		}
	}
	e.status = fmt.Sprintf("Play selection    /    %d    Ctrl+K to keep spawned entities", len(p.selected))
	e.layer = nil
}

func (e *editor) keepPlay() error {
	p := e.play
	if p == nil || !p.ejected || p.failure != nil {
		return errors.New("eject before keeping entities")
	}
	st, _ := world.StoreOf(p.view)
	ids, err := e.doc.KeepSpawned(st, p.selected)
	if len(ids) > 0 {
		for id := range ids {
			p.original[id] = true
		}
		p.selected = nil
		e.status = fmt.Sprintf("Kept    /    %d spawned entities", len(ids))
		e.browser.page.status = e.status
		if syncErr := e.syncRows(ids); syncErr != nil {
			return errors.Join(err, syncErr)
		}
		e.refresh()
	}
	return err
}
