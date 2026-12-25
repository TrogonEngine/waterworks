package main

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// Drive a picked edit through both exits from Play. The preview uses generated
// mesh IDs, so find the crate by its snapped position in the presentation world.
func TestSnappedPlayIsolation(t *testing.T) {
	for _, exit := range []string{"stop", "script-failure"} {
		t.Run(exit, func(t *testing.T) {
			e := playEditor(t)
			e.debugLevers = true
			if !e.pick(593, 470) || e.rows[e.selected].name != "crate" {
				t.Fatal("could not pick crate")
			}
			snapshot := func() []byte {
				t.Helper()
				b, err := e.doc.Snapshot()
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			old := snapshot()
			origin := e.position()
			e.mode = translate
			dragAxis(t, e, 0, 34, true, false)
			pos := e.position()
			if pos != origin.Add(vec{.5, 0, 0}) {
				t.Fatalf("snap %v -> %v", origin, pos)
			}
			authored := sha256.Sum256(snapshot())
			unchanged := unchangedAfterStop(t, e)
			if err := e.startPlay(); err != nil {
				t.Fatal(err)
			}
			p := e.play
			st, _ := world.StoreOf(p.view)
			var mesh *gfx.MeshInstance
			for i := range st.Len() {
				entity := st.At(i)
				tr, ok := st.Get(entity, world.TransformComponentID).(*world.Transform)
				if !ok || tr.Position != pos {
					continue
				}
				if m, ok := st.Get(entity, gfx.MeshInstanceComponentID).(*gfx.MeshInstance); ok {
					if mesh != nil {
						t.Fatal("ambiguous preview crate")
					}
					mesh = m
				}
			}
			if mesh == nil {
				t.Fatal("Play did not consume snapped crate", pos)
			}
			// Substitute a different material only on the live Play instance.
			wall := uuid.MustParse("dd2771df-356a-4913-bd4c-331b3937d106")
			if mesh.Material == wall {
				t.Fatal("expected material change")
			}
			mesh.Material = wall
			if exit == "script-failure" {
				pullDebugLever(t, e, 0)
				if !p.paused || p.failure == nil || !strings.Contains(p.failure.Error(), "maps.panic") {
					t.Fatal("script failure not caught", p.failure)
				}
			}
			if mesh.Material != wall || sha256.Sum256(snapshot()) != authored {
				t.Fatal("preview material or scene changed unexpectedly")
			}
			if err := e.stopPlay(); err != nil {
				t.Fatal(err)
			}
			unchanged()
			if p.view.Alive() || e.position() != pos {
				t.Fatal("preview survived Stop or edit disappeared")
			}
			e.shortcut(ctrl(platform.KeyZ))
			if e.doc.Dirty() || e.position() != origin || !bytes.Equal(snapshot(), old) {
				t.Fatal("one undo must restore the original scene", e.status)
			}
			t.Logf("snapped scene %x restored, one undo to %x", authored, sha256.Sum256(old))
		})
	}
}
