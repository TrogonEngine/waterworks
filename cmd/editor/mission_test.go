package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/agents/proposal"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func TestMissionControl(t *testing.T) {
	e := playEditor(t)
	dir := filepath.Join("testdata", "scenarios", "refgame")
	data, err := os.ReadFile(filepath.Join("../..", dir, "slice.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.root, dir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, dir, "slice.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	original := e.dock
	e.shortcut(ctrl(platform.KeyK))
	if e.lab == nil || !e.lab.mission || !e.lab.focus {
		t.Fatal("goal shortcut")
	}
	t.Cleanup(func() {
		if err := e.shutdownLab(); err != nil {
			t.Error(err)
		}
	})
	l := e.lab
	b := e.packet().MissionControls()
	clickLab(e, b.Claude)
	if _, ok := l.provider.(proposal.ClaudeCode); !ok || l.done != nil {
		t.Fatal("Claude selection")
	}
	clickLab(e, b.Codex)
	if _, ok := l.provider.(proposal.Codex); !ok || l.done != nil {
		t.Fatal("Codex selection")
	}
	// Use a provider that cannot leave this process.
	model := &labFake{}
	l.provider = model
	l.available = true
	clickLab(e, b.Run)
	clickLab(e, b.Claude)
	awaitLab(t, e)
	if l.model != "Codex" || !e.labPacket().Mission.HasResult || model.data != "" {
		t.Fatal(l.summary)
	}
	clickLab(e, b.Explain)
	awaitLab(t, e)
	if !strings.Contains(model.data, "slice") || l.tab != 1 {
		t.Fatal(model.data)
	}
	clickLab(e, b.Attach)
	clickLab(e, b.Auto)
	e.shortcut(ctrl(platform.KeyLeftControl))
	e.shortcut(ctrl(platform.KeyK))
	for _, ch := range "Raise the crate by 10 cm" {
		e.handlePress(press{event: core.InputEvent{Kind: core.InputText, X: float32(ch)}})
	}
	clickLab(e, b.Submit)
	awaitLab(t, e)
	if !l.preview || len(l.comparisons[0]) < 2 || e.doc.Dirty() || model.req.Evidence != model.data || l.tab != 2 {
		t.Fatal(l.notice, l.comparisons, model.req)
	}
	clickLab(e, b.Reject)
	if l.preview || e.doc.Dirty() {
		t.Fatal("discard wrote the document")
	}
	clickLab(e, b.Detail)
	if l.mission {
		t.Fatal("drawer unavailable")
	}
	e.shortcut(ctrl(platform.KeyK))
	if !l.mission || len(l.reports) == 0 {
		t.Fatal("return to workspace lost result")
	}
	clickLab(e, b.Hierarchy)
	if e.lab != nil || e.dock != original {
		t.Fatal("manual mode")
	}
}

func TestMissionLayout(t *testing.T) {
	e := playEditor(t)
	e.openMission(false)
	var painter widgets.EditorPainter
	for _, size := range []image.Point{{1440, 900}, {1024, 720}, {800, 600}} {
		e.width, e.height = size.X, size.Y
		for step := range 3 {
			e.selectModel(step == 1)
			e.lab.field.replace("A")
			p := e.packet()
			b := p.MissionControls()
			c := p.Controls()
			if b.Goal.Empty() || b.Goal.Overlaps(b.Submit) || b.Submit.Overlaps(c.Playtests) || b.Explain.Overlaps(b.Bottom) || b.Detail.Overlaps(b.Auto) || b.Codex.Overlaps(b.Claude) {
				t.Fatal(size, b)
			}
			img := painter.Overlay(p)
			ref := widgets.EditorOverlay(p)
			if !bytes.Equal(img.Pix, ref.Pix) {
				for i, v := range img.Pix {
					if ref.Pix[i] != v {
						t.Fatalf("stale mission pixels at %v step %d pixel %d,%d", size, step, i%img.Stride/4, i/img.Stride)
					}
				}
			}
		}
	}
}
