package main

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/agents/proposal"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/inspector"
)

func selectedProposalBlock(t *testing.T) (*editor, proposalTarget) {
	t.Helper()
	e, _ := newTestEditor(t)
	if err := e.addBlock(); err != nil {
		t.Fatal(err)
	}
	target, err := e.proposalTarget()
	if err != nil {
		t.Fatal(err)
	}
	if target.Entity.Name != "Block 1" || target.Entity.Position != [3]float32{0, .5, 0} || target.Entity.Scale != [3]float32{1, 1, 1} {
		t.Fatalf("unexpected captured context: %+v", target)
	}
	return e, target
}

func TestProposalSceneReviewPreviewApplyUndo(t *testing.T) {
	e, target := selectedProposalBlock(t)
	name := "Platform"
	alt := proposal.Alternative{Title: "Raise platform", Rationale: "Improve sight lines", Name: &name, Position: &[3]float32{1, 2, 3}, Rotation: &[3]float32{30, 45, 60}, Scale: &[3]float32{2, .5, 4}}
	snapshot := func() []byte {
		t.Helper()
		b, err := e.doc.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	old := snapshot()
	view, _ := world.StoreOf(e.view)
	proxy := func() world.Transform {
		return *view.Get(e.rows[e.selected].proxy, world.TransformComponentID).(*world.Transform)
	}
	start := proxy()
	lines, err := e.reviewProposal(target, alt)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 || !strings.Contains(lines[0], name) || !strings.Contains(lines[1], "[1 2 3]") || proxy() != start {
		t.Fatalf("review %q view %+v", lines, proxy())
	}
	preview, err := e.previewProposal(target, alt)
	if err != nil || !slices.Equal(lines, preview) {
		t.Fatal(preview, err)
	}
	if p := proxy(); p.Position != *alt.Position || p.Rotation != inspector.Rotation(*alt.Rotation) || p.Scale != (vec{1, .25, 2}) {
		t.Fatalf("unexpected proposed proxy: %+v", p)
	}
	renameOnly := proposal.Alternative{Title: "Label", Rationale: "Make it easy to find", Name: &name}
	if _, err := e.previewProposal(target, renameOnly); err != nil || proxy() != start {
		t.Fatalf("second alternative inherited first pose: %+v %v", proxy(), err)
	}
	if _, err := e.previewProposal(target, alt); err != nil {
		t.Fatal(err)
	}
	e.clearProposalPreview()
	if proxy() != start || e.doc.Revision() != target.Revision || !bytes.Equal(old, snapshot()) {
		t.Fatal("preview mutated document or leaked proxy")
	}
	if _, ok := e.view.App().World("editor:proposal"); ok {
		t.Fatal("scratch world leaked")
	}
	var changes int
	e.doc.World().Commands().OnResult(func(r *core.BatchResult) {
		if r.Author.Kind == core.AuthorAgent {
			changes += len(r.Changes)
		}
	})
	if err := e.applyProposal(target, alt); err != nil {
		t.Fatal(err)
	}
	after := snapshot()
	if changes != 4 || !e.doc.Dirty() || e.rows[e.selected].name != name || proxy().Position != *alt.Position || bytes.Equal(old, after) {
		t.Fatalf("expected one four-field agent edit, got %d changes, %s, %v", changes, e.rows[e.selected].name, proxy())
	}
	if err := e.applyProposal(target, alt); err == nil {
		t.Fatal("accepted a second click on a stale proposal")
	}
	if err := e.doc.Undo(); err != nil {
		t.Fatal(err)
	}
	e.refresh()
	if !bytes.Equal(snapshot(), old) || proxy() != start || e.rows[e.selected].name != "Block 1" {
		t.Fatal("one undo did not restore the original")
	}
	if _, err := e.reviewProposal(target, alt); err == nil {
		t.Fatal("undo incorrectly made an old target current")
	}
	if err := e.doc.Redo(); err != nil {
		t.Fatal(err)
	}
	e.refresh()
	if !bytes.Equal(snapshot(), after) {
		t.Fatal("redo lost accepted proposal")
	}
}

func TestProposalSceneRefusesStaleAndInvalid(t *testing.T) {
	e, target := selectedProposalBlock(t)
	alt := proposal.Alternative{Title: "Move", Rationale: "Reposition the block", Position: &[3]float32{1, 2, 3}}
	refuse := func(a proposal.Alternative) {
		t.Helper()
		revision := e.doc.Revision()
		if _, err := e.reviewProposal(target, a); err == nil {
			t.Fatal("review accepted invalid proposal")
		}
		if err := e.applyProposal(target, a); err == nil || revision != e.doc.Revision() {
			t.Fatal("invalid proposal changed the scene", err)
		}
	}
	bad := alt
	bad.Scale = &[3]float32{0, 0, 0}
	refuse(bad)
	bad = alt
	bad.Position = &[3]float32{float32(math.NaN()), 1, 1}
	refuse(bad)
	bad = alt
	bad.Position = &target.Entity.Position
	refuse(bad)
	e.play = &play{}
	refuse(alt)
	e.play = nil
	e.doc.World().SetReadOnly(true)
	refuse(alt)
	e.doc.World().SetReadOnly(false)
	i := e.selected
	e.selectRow((i+1)%len(e.rows), false, false)
	refuse(alt)
	e.selectRow(i, true, false)
	refuse(alt)
	e.selectRow(i, false, false)
	if err := e.checkProposalTarget(target); err != nil {
		t.Fatal(err)
	}
	if _, err := e.previewProposal(target, alt); err != nil {
		t.Fatal(err)
	}
	if err := e.doc.Edit("Human edit", core.SetField(target.id, world.TransformComponentID, 1, core.Vec3Value([3]float32{11, 12, 13}))); err != nil {
		t.Fatal(err)
	}
	refuse(alt)
	if e.position() != (vec{11, 12, 13}) {
		t.Fatal("overwrote human edit")
	}
	view, _ := world.StoreOf(e.view)
	if tr := view.Get(e.rows[e.selected].proxy, world.TransformComponentID).(*world.Transform); tr.Position != e.position() {
		t.Fatal("stale preview still masks the human edit")
	}
}

func TestProposalSceneLocked(t *testing.T) {
	e, target := selectedProposalBlock(t)
	st, _ := world.StoreOf(e.doc.World())
	obj, _ := st.Lookup(target.id)
	info, err := st.Add(obj, world.EditorInfoComponentID)
	if err != nil {
		t.Fatal(err)
	}
	info.(*world.EditorInfo).Locked = true
	if _, err := e.proposalTarget(); err == nil {
		t.Fatal("accepted locked target")
	}
}
