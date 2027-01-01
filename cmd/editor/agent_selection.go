//go:build agentapi

package main

import (
	"uuid"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/trogon/core"
)

// humanSelection answers agentapi.Config.HumanSelection: the rows marked
// in the open document, the inspector's first. It runs on the App
// goroutine, as the editor's own frame does.
func (e *editor) humanSelection(w *core.World) []uuid.UUID {
	if e.doc == nil || e.doc.World() != w || e.play != nil || len(e.rows) == 0 {
		return nil
	}
	ids := []uuid.UUID{e.rows[e.selected].id}
	for _, id := range e.selectedIDs() {
		if id != ids[0] {
			ids = append(ids, id)
		}
	}
	return ids
}

// feedOf connects the editor's halos to the API.
func feedOf(api *agentapi.Plugin) *agentFeed {
	return &agentFeed{version: api.PresenceVersion, pause: api.Pause, read: func(world string) []agentPresence {
		list := api.Presence(world)
		out := make([]agentPresence, len(list))
		for i, p := range list {
			out[i] = agentPresence{session: p.Session, name: p.AgentID, paused: p.Paused, active: p.Active,
				selection: p.Selection, edited: p.Edited, editedAt: p.EditedAt, label: p.Label}
		}
		return out
	}}
}
