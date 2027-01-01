package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/agents/proposal"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/rooms"
)

func TestProposalSceneLevelMatchesApproval(t *testing.T) {
	for _, tc := range []struct{ file, name string }{
		{"waterworks.scene", "wall east"},
		{"gallery.scene", "slate lamp"},
		{"store.scene", "07/03/bottle 47"},
		{"bottle.prefab", ""},
	} {
		t.Run(tc.file, func(t *testing.T) {
			e := playEditor(t)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			// Another room is dirty and must be present in both runs.
			check(e.nextRoom())
			check(e.addBlock())
			other, err := e.doc.Snapshot()
			check(err)
			b, err := e.levelSources()
			check(err)
			check(e.activateRoom(tc.file, b))
			for i, r := range e.rows {
				if tc.name == "" || r.name == tc.name {
					e.selectRow(i, false, false)
					break
				}
			}
			target, err := e.proposalTarget()
			check(err)
			if tc.name != "" && e.rows[e.selected].name != tc.name {
				t.Fatal("missing target", tc.name)
			}
			read := func() []byte {
				data, err := os.ReadFile(filepath.Join(e.root, e.file))
				check(err)
				return data
			}
			disk := read()
			before, err := e.levelSources()
			check(err)
			alt := proposal.Alternative{Title: "Shift", Rationale: "Test the passage", Position: &[3]float32{1, 2, 3}}
			// Keep an unrelated alternative visible while testing.
			shown := alt
			shown.Position = &[3]float32{4, 5, 6}
			_, err = e.previewProposal(target, shown)
			check(err)
			v, _ := world.StoreOf(e.view)
			proxy := v.Get(e.rows[e.selected].proxy, world.TransformComponentID).(*world.Transform)
			pose := *proxy
			predicted, err := e.proposedLevel(target, alt)
			check(err)
			if !bytes.Equal(predicted.Scenes[1], other) || rooms.ContentHash(predicted) == rooms.ContentHash(before) {
				t.Fatal("missing proposal or unsaved neighbouring room")
			}
			if *proxy != pose || e.doc.Revision() != target.Revision || e.doc.Dirty() || !bytes.Equal(disk, read()) {
				t.Fatal("test modified the viewport, document or file")
			}
			unchanged, err := e.levelSources()
			check(err)
			if rooms.ContentHash(unchanged) != rooms.ContentHash(before) {
				t.Fatal("test leaked into the live bundle")
			}
			check(e.applyProposal(target, alt))
			actual, err := e.levelSources()
			check(err)
			if rooms.ContentHash(actual) != rooms.ContentHash(predicted) {
				t.Fatal("preview differs from the accepted scene")
			}
			if b, err := e.proposedLevel(target, alt); err == nil || b != nil {
				t.Fatal("tested stale proposal")
			}
		})
	}
}
