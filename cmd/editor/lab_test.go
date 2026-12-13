package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/agents/proposal"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/core/contracts/ui"
	widgets "github.com/trogonengine/editor/ui"
	"github.com/trogonengine/waterworks/game/autopilot"
)

type labFake struct {
	data string
	req  proposal.Request
}

func (f *labFake) Explain(_ context.Context, data string) (string, error) {
	f.data = data
	return "Check the final interaction.", nil
}
func (f *labFake) Propose(_ context.Context, req proposal.Request) (proposal.Plan, error) {
	f.req = req
	pos := req.Entity.Position
	pos[1] += .1
	name := "Second option"
	return proposal.Plan{Alternatives: []proposal.Alternative{{Title: "Lift ten centimetres", Rationale: "Test the new height.", Position: &pos}, {Title: "Rename", Rationale: "Clarify the label.", Name: &name}}}, nil
}

func startTestLab(t *testing.T, e *editor) *labFake {
	t.Helper()
	e.shortcut(ctrl(platform.KeyG))
	if e.lab == nil {
		t.Fatal("shortcut did not open lab")
	}
	t.Cleanup(func() {
		if err := e.shutdownLab(); err != nil {
			t.Error(err)
		}
	})
	model := &labFake{}
	e.lab.provider = model
	e.lab.available = true
	return model
}

func clickLab(e *editor, r image.Rectangle) {
	p := r.Min.Add(r.Size().Div(2))
	e.handlePress(press{event: core.InputEvent{Device: core.DeviceMouse, Kind: core.InputPress}, x: float32(p.X), y: float32(p.Y)})
}

func awaitLab(t *testing.T, e *editor) {
	t.Helper()
	limit := time.Now().Add(time.Minute)
	for e.lab.done != nil {
		if time.Now().After(limit) {
			t.Fatal("timeout", e.lab.notice)
		}
		e.pollLab()
		if e.lab.done != nil {
			time.Sleep(time.Millisecond)
		}
	}
	if e.lab.notice != "" {
		t.Fatal(e.lab.notice)
	}
}

func labShot(t *testing.T, e *editor, name string) {
	t.Helper()
	if dir := os.Getenv("TROGON_LAB_SHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, widgets.EditorOverlay(e.packet())); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLabFailureToCheckedEdit(t *testing.T) {
	e := playEditor(t)
	dir := filepath.Join("testdata", "scenarios", "refgame")
	data, err := os.ReadFile(filepath.Join("../..", dir, "slice.json"))
	if err != nil {
		t.Fatal(err)
	}
	sc, err := autopilot.Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	broken, err := sc.Mutated()
	if err != nil {
		t.Fatal(err)
	}
	broken.Capture = true
	bad, err := json.Marshal(broken)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.root, dir), 0700); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string][]byte{"slice": data, "skip-interaction": bad} {
		if err := os.WriteFile(filepath.Join(e.root, dir, name+".json"), src, 0600); err != nil {
			t.Fatal(err)
		}
	}
	model := startTestLab(t, e)
	l := e.lab
	b := ui.LabBounds(e.width, e.height, false)
	clickLab(e, b.Primary)
	awaitLab(t, e)
	m := e.labPacket()
	if m.Summary != "1 passed    /    1 failed" || m.Rows[m.Selected].Status != "FAIL" || model.data != "" {
		t.Fatal(m, model.data)
	}
	labShot(t, e, "failed")
	clip := &fieldClipTest{}
	l.field.clip = clip
	clickLab(e, b.Copy)
	clickLab(e, b.Action)
	awaitLab(t, e)
	if model.data != clip.text || !strings.Contains(model.data, "pumps") || strings.Contains(model.data, "slice") || !strings.Contains(strings.Join(e.labPacket().Details, " "), "final interaction") {
		t.Fatal(model.data, clip.text)
	}
	clickLab(e, b.Edits)
	orig := l.target
	if l.request().Evidence != "" {
		t.Fatal("attached result without permission")
	}
	edit := ui.LabBounds(e.width, e.height, true)
	clickLab(e, image.Rect(edit.List.Min.X, edit.List.Min.Y, edit.List.Max.X, edit.List.Min.Y+ui.LabRowHeight))
	if l.request().Evidence != clip.text {
		t.Fatal("wrong attached result")
	}
	for _, ch := range "Raise by 10 cm" {
		e.handlePress(press{event: core.InputEvent{Kind: core.InputText, X: float32(ch)}})
	}
	e.shortcut(key(platform.KeyEnter))
	if l.done != nil {
		t.Fatal("Enter sent a request")
	}
	clickLab(e, edit.Primary)
	awaitLab(t, e)
	if model.req.Prompt != "Raise by 10 cm" || model.req.Evidence != clip.text || model.req.Entity != orig.Entity || !l.preview || e.doc.Dirty() {
		t.Fatal(l.notice, model.req)
	}
	labShot(t, e, "preview")
	clickLab(e, edit.Secondary)
	if l.preview || e.labPacket().CanApply {
		t.Fatal("original view can commit")
	}
	clickLab(e, edit.Secondary)
	clickLab(e, edit.Primary)
	e.shortcut(key(platform.KeyDown))
	awaitLab(t, e)
	if l.choice != 0 || len(l.comparisons[0]) < 2 || e.doc.Revision() != orig.Revision {
		t.Fatal(l.choice, l.comparisons)
	}
	e.shortcut(key(platform.KeyDown))
	if l.choice != 1 || len(l.comparisons[l.choice]) != 0 {
		t.Fatal("comparison escaped its alternative")
	}
	e.shortcut(key(platform.KeyUp))
	clickLab(e, edit.Action)
	if !e.doc.Dirty() || e.position()[1] != orig.Entity.Position[1]+.1 || l.editing || len(l.reports) != 0 {
		t.Fatal(e.position(), l.notice)
	}
	e.shortcut(key(platform.KeyEscape))
	revision := e.doc.Revision()
	e.shortcut(ctrl(platform.KeyZ))
	if e.position()[1] != orig.Entity.Position[1]+.1 {
		t.Fatal("Ctrl+Z reverted the agent proposal", e.position())
	}
	if err := e.doc.UndoBatch(revision, ""); err != nil {
		t.Fatal(err)
	}
	if e.position() != orig.Entity.Position {
		t.Fatal("undo", e.position())
	}
}

func TestLabPasteAndDiscard(t *testing.T) {
	e, target := selectedProposalBlock(t)
	startTestLab(t, e)
	l := e.lab
	e.labTab(true)
	l.field.replace("Rename")
	clip := &fieldClipTest{}
	l.field.clip = clip
	e.copyLab()
	if !strings.Contains(clip.text, "Block 1") {
		t.Fatal(clip.text)
	}
	clip.text = `{"alternatives":[{"title":"Rename","name":"Block 2","rationale":"Clarity"}]}`
	e.labSecondary()
	if !l.preview {
		t.Fatal(l.notice)
	}
	e.shortcut(key(platform.KeyEscape))
	if e.lab != nil || e.checkProposalTarget(target) != nil {
		t.Fatal("discard modified document")
	}
}

func TestLabCancelIsolatesOldReply(t *testing.T) {
	e := playEditor(t)
	startTestLab(t, e)
	e.startLabJob("Blocking", func(ctx context.Context) labResult { <-ctx.Done(); return labResult{summary: "stale"} })
	old := e.lab.done
	e.labPrimary()
	e.startLabJob("New", func(context.Context) labResult { return labResult{summary: "new"} })
	awaitLab(t, e)
	select {
	case <-old:
	case <-time.After(3 * time.Second):
		t.Fatal("task not cancelled")
	}
	e.pollLab()
	if e.lab.summary != "new" {
		t.Fatal(e.lab.summary)
	}
}

func TestLabSweepAndCompareUnsavedProposal(t *testing.T) {
	if testing.Short() {
		t.Skip("648 simulation runs")
	}
	e := playEditor(t)
	b, err := e.levelSources()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.activateRoom("sluice.scene", b); err != nil {
		t.Fatal(err)
	}
	for i, r := range e.rows {
		if r.name == "tall step" {
			e.selectRow(i, false, false)
			break
		}
	}
	startTestLab(t, e)
	e.labSecondary()
	awaitLab(t, e)
	m := e.labPacket()
	if m.Rows[m.Selected].Name != "39 cm" || !strings.Contains(m.Summary, "29–38") {
		t.Fatal(m.Summary, m.Rows[m.Selected])
	}
	e.labTab(true)
	e.lab.field.replace("Raise by 10 cm")
	e.labPrimary()
	awaitLab(t, e)
	e.labPrimary()
	awaitLab(t, e)
	lines := e.lab.comparisons[0]
	t.Log(lines)
	if len(lines) != 2 || !strings.Contains(lines[0], "29–38") || !strings.Contains(lines[1], "29–48") || e.doc.Dirty() {
		t.Fatal(lines, e.lab.target.Entity)
	}
	labShot(t, e, "compare")
}
