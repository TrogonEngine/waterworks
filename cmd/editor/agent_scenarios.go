//go:build agentapi

package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
)

// agentScenarios serves test.run and test.save in the editor (M5.4 and
// the M5 exit gate, blueprint §16.8): the project's corpus,
// testdata/scenarios/refgame under -project, run against the level as
// saved on disk, or, with world "ws:<id>", against what the agent built
// in that workspace before it merges. For a scene outside a level they play
// the level in the build. It returns nil when the project has no corpus.
func (e *editor) agentScenarios() *agentapi.Scenarios {
	if filepath.Ext(e.file) != ".scene" {
		return nil
	}
	p := playtest.NewProject(e.root, e.file)
	if info, err := os.Stat(p.Dir); err != nil || !info.IsDir() {
		return nil
	}
	if _, err := p.Bundle(nil); errors.Is(err, rooms.ErrNotLevel) {
		// A scene outside a level: its checks play the level in the build.
		h := playtest.NewHost(e.root, rooms.Sources)
		return &agentapi.Scenarios{Dir: h.Dir, Run: h.Run}
	}
	return &agentapi.Scenarios{Dir: p.Dir, Run: p.Run, RunFiles: p.RunFiles, Snapshot: workspaceFiles}
}

// workspaceFiles writes an agent's workspace out as the room file it was
// forked from (agentapi.Scenarios.Snapshot), on the App goroutine.
func workspaceFiles(w *core.World) (map[string][]byte, error) {
	ws, ok := document.WorkspaceOf(w)
	if !ok {
		return nil, errors.New("not a workspace forked from a document")
	}
	d := ws.Document()
	data, err := d.SnapshotPreview(ws.World(), nil)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{filepath.Base(d.Source().Path): data}, nil
}

// openAgentRooms opens every room of the level as a document, so agents
// can address each sub-scene as edit:<room> (one writer per sub-scene,
// M5.1) without the human opening it first. A scene outside a level
// opens nothing more.
func (e *editor) openAgentRooms() error {
	if agentFlags == nil || *agentFlags.socket == "" || filepath.Ext(e.file) != ".scene" {
		return nil
	}
	b, err := e.levelSources()
	if err != nil {
		return nil // standalone or unresolved: agents see the open document only
	}
	for _, name := range b.RoomFiles {
		if _, err := e.roomDocument(filepath.Join(filepath.Dir(e.level), name), b); err != nil {
			return err
		}
	}
	return nil
}
