package main

import (
	"context"
	"fmt"
	"image"
	"unicode"

	"github.com/trogonengine/trogon/agents/proposal"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
)

type labProvider interface {
	proposal.Provider
	Explain(context.Context, string) (string, error)
}

type playtestLab struct {
	mission, focus, auto    bool
	dock                    ui.Dock
	trace                   []string
	model                   string
	tab, feedScroll         int
	attach                  bool
	progress                <-chan labProgress
	current                 labProgress
	provider                labProvider
	available               bool
	done                    <-chan labResult
	cancel                  context.CancelFunc
	notice, summary         string
	reports                 []labReport
	index, scroll           int
	sweep, editing, preview bool
	field                   schemaPanel
	target                  proposalTarget
	plan                    proposal.Plan
	choice                  int
	changes                 []string
	comparisons             map[int][]string
}

func (e *editor) openLab() {
	if e.play != nil || e.mat != nil || e.viewportGesture() || e.pendingPick != nil || e.split.part != 0 || e.lab != nil {
		return
	}
	e.rowDrag = nil
	e.filterFocus = false
	e.menu = menuState{}
	l := &playtestLab{dock: e.dock}
	l.field.history = []fieldEdit{{}}
	if e.win != nil {
		l.field.clip = e.win
	}
	names, err := playtest.Files(e.root)
	for _, name := range names {
		l.reports = append(l.reports, labReport{row: ui.LabRow{Name: name, Status: "IDLE", Value: "Ready"}})
	}
	l.summary = fmt.Sprintf("%d scenarios ready", len(names))
	if err != nil {
		l.summary = err.Error()
	}
	e.lab = l
	e.selectModel(e.useClaude)
	l.logEvent(l.summary)
	l.logEvent("Opened " + e.file)
	e.layer = nil
}

func (e *editor) closeLab() {
	l := e.lab
	l.stop()
	if l.preview {
		e.clearProposalPreview()
	}
	e.dock = l.dock
	e.lab = nil
	e.layer = nil
}

func (e *editor) labTab(edit bool) {
	l := e.lab
	if l.preview {
		e.clearProposalPreview()
	}
	l.plan = proposal.Plan{}
	l.choice, l.scroll = 0, 0
	l.editing, l.preview = edit, false
	l.attach = false
	l.notice = ""
	if edit {
		t, err := e.proposalTarget()
		if err != nil {
			l.notice = err.Error()
			l.editing = false
			return
		}
		l.target = t
	}
}

func (l *playtestLab) request() proposal.Request {
	r := proposal.Request{Prompt: l.field.history[l.field.cursor].text, Entity: l.target.Entity}
	if l.attach && len(l.reports) > 0 {
		r.Evidence = l.reports[l.index].evidence
	}
	return r
}

func (e *editor) showPlan(plan proposal.Plan) {
	l := e.lab
	if err := plan.Validate(l.request()); err != nil {
		l.notice = err.Error()
		return
	}
	l.plan = plan
	l.comparisons = make(map[int][]string)
	e.chooseLab(0)
}

func (e *editor) chooseLab(i int) {
	l := e.lab
	l.scroll = 0
	l.notice = ""
	if !l.editing {
		l.index = min(max(i, 0), max(0, len(l.reports)-1))
		return
	}
	if len(l.plan.Alternatives) == 0 {
		return
	}
	l.choice = min(max(i, 0), len(l.plan.Alternatives)-1)
	changes, err := e.previewProposal(l.target, l.plan.Alternatives[l.choice])
	l.preview = err == nil
	l.changes = changes
	if err != nil {
		l.notice = err.Error()
	}
}

func (e *editor) labPrimary() {
	l := e.lab
	if l.done != nil {
		l.stop()
		l.logEvent("Cancelled")
		if l.mission && len(l.plan.Alternatives) == 0 {
			l.editing = false
		}
		l.notice = "Cancelled"
		if !l.editing && len(l.reports) == 0 {
			l.summary = "Run cancelled"
		}
		return
	}
	if !l.editing {
		e.runLab(false)
		return
	}
	if len(l.plan.Alternatives) > 0 {
		e.compareLab()
		return
	}
	if !l.available {
		l.notice = l.model + " unavailable. Install its CLI and sign in."
		return
	}
	req, model := l.request(), l.provider
	if err := req.Validate(); err != nil {
		l.notice = err.Error()
		return
	}
	if err := e.checkProposalTarget(l.target); err != nil {
		l.notice = err.Error()
		return
	}
	e.startLabJob("Asking "+l.model+" for alternatives…", func(ctx context.Context) labResult {
		p, err := model.Propose(ctx, req)
		return labResult{plan: p, err: err}
	})
}

func (e *editor) labSecondary() {
	l := e.lab
	if !l.editing {
		e.runLab(true)
		return
	}
	if len(l.plan.Alternatives) > 0 {
		if l.preview {
			e.clearProposalPreview()
			l.preview = false
		} else {
			e.chooseLab(l.choice)
		}
		return
	}
	if l.field.clip == nil {
		l.notice = "Clipboard unavailable"
		return
	}
	text, err := l.field.clip.ClipboardRead()
	if err != nil {
		l.notice = "Could not read clipboard"
		return
	}
	p, err := proposal.Parse([]byte(text), l.request())
	if err != nil {
		l.notice = err.Error()
		return
	}
	e.showPlan(p)
}

func (e *editor) labAction() {
	l := e.lab
	if l.editing {
		if !l.preview {
			return
		}
		err := e.applyProposal(l.target, l.plan.Alternatives[l.choice])
		l.preview = false
		if err != nil {
			l.notice = err.Error()
			return
		}
		e.labTab(false)
		l.reports = nil
		l.index = 0
		l.summary = "Scene changed. Run tests again."
		l.logEvent("Applied one edit to " + l.target.Entity.Name)
		l.notice = "Applied one edit. Close the lab and press Ctrl+Z to undo."
		return
	}
	if len(l.reports) == 0 || l.reports[l.index].evidence == "" {
		return
	}
	if !l.available {
		l.notice = l.model + " unavailable. Install its CLI and sign in."
		return
	}
	data, model := l.reports[l.index].evidence, l.provider
	e.startLabJob("Asking "+l.model+" about this result…", func(ctx context.Context) labResult {
		text, err := model.Explain(ctx, data)
		return labResult{diagnosis: text, err: err}
	})
}

func (e *editor) copyLab() {
	l := e.lab
	var data string
	if l.editing {
		var err error
		data, err = proposal.Brief(l.request())
		if err != nil {
			l.notice = err.Error()
			return
		}
	} else if len(l.reports) > 0 {
		data = l.reports[l.index].evidence
	}
	if data == "" {
		return
	}
	if l.field.clip == nil || l.field.clip.ClipboardWrite(data) != nil {
		l.notice = "Clipboard unavailable"
		return
	}
	l.notice = "Copied to clipboard"
}

func (e *editor) labKey(k chord) {
	if e.lab.mission {
		e.missionKey(k)
		return
	}
	if k == ctrl(platform.KeyK) {
		e.openMission(true)
		return
	}
	e.layer = nil
	l := e.lab
	if k.key == platform.KeyEscape || k == ctrl(platform.KeyG) {
		e.closeLab()
		return
	}
	if l.done != nil {
		return
	}
	switch k.key {
	case platform.KeyTab:
		e.labTab(!l.editing)
	case platform.KeyUp, platform.KeyDown:
		i := l.index
		if l.editing {
			i = l.choice
		}
		if k.key == platform.KeyUp {
			i--
		} else {
			i++
		}
		e.chooseLab(i)
	case platform.KeyPageUp, platform.KeyPageDown:
		delta := 4
		if k.key == platform.KeyPageUp {
			delta = -4
		}
		e.scrollLab(delta)
	case platform.KeyEnter:
		if !l.editing {
			e.labPrimary()
		}
	default:
		if l.editing && len(l.plan.Alternatives) == 0 {
			l.field.editKey(k)
			l.notice = l.field.message
		}
	}
}

func (e *editor) scrollLab(delta int) {
	l := e.lab
	b := ui.LabBounds(e.width, e.height, l.editing)
	l.scroll = max(0, min(len(e.labPacket().Details)-b.Lines(), l.scroll+delta))
}

func (e *editor) labInput(input press) {
	l, ev := e.lab, input.event
	if ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0 {
		l.focus = false
		e.layer = nil
		return
	}
	if l.mission && l.done == nil && len(l.plan.Alternatives) == 0 && ev.Device == core.DeviceMouse && e.cameraButton(ev, input.x, input.y) {
		l.focus = false
		e.layer = nil
		return
	}
	if ev.Kind == core.InputText && !input.ctrl && (l.editing && !l.mission || l.mission && l.focus) && l.done == nil && len(l.plan.Alternatives) == 0 {
		if ch := rune(ev.X); !unicode.IsControl(ch) {
			l.field.replace(string(ch))
			l.notice = l.field.message
			e.layer = nil
		}
		return
	}
	if ev.Device != core.DeviceMouse || (ev.Kind != core.InputScroll && (ev.Kind != core.InputPress || ev.Code != 0)) {
		return
	}
	x, y := input.x, input.y
	if e.win != nil {
		w, h := e.win.FramebufferSize()
		if w <= 0 || h <= 0 {
			return
		}
		x *= float32(e.width) / float32(w)
		y *= float32(e.height) / float32(h)
	}
	e.layer = nil
	pt := image.Pt(int(x), int(y))
	b := ui.LabBounds(e.width, e.height, l.editing)
	left, _, _ := e.dock.Sizes(e.width, e.height)
	tree := !l.mission && !l.editing && pt.X < left && pt.Y >= ui.HierarchyFirst && !pt.In(b.Panel)
	if ev.Kind == core.InputScroll {
		if l.done != nil || ev.Y == 0 {
			return
		}
		n := 1
		if ev.Y < 0 {
			n = -1
		}
		if tree {
			e.scroll = e.first() + n*3
			e.scroll = e.first()
			return
		}
		if l.mission {
			e.missionScroll(pt, n)
			return
		}
		if pt.In(b.List) {
			i := l.index
			if l.editing {
				i = l.choice
			}
			e.chooseLab(i + n)
		} else {
			e.scrollLab(n)
		}
		return
	}
	if l.mission {
		e.missionClick(pt, input)
		return
	}
	switch {
	case pt.In(b.Provider):
		e.selectModel(!e.useClaude)
	case pt.In((&ui.Editor{Width: e.width, Height: e.height, Menu: e.menuPacket()}).Controls().Playtests):
		e.openMission(true)
	case pt.In(b.Close):
		e.closeLab()
	case pt.In(b.Primary):
		e.labPrimary()
	case l.done != nil:
		return
	case tree:
		row := (pt.Y - ui.HierarchyFirst) / ui.EditorRow
		i := e.first() + row
		if row < e.pageSize() && i < e.rowCount() {
			file, j, _ := e.rowAt(i)
			if file == e.file && j >= 0 {
				e.selectRow(j, false, false)
				l.notice = "Selected " + e.rows[j].name + " · Open Scene edits to propose a change"
			}
		}
	case pt.In(b.Tests) && l.editing:
		e.labTab(false)
	case pt.In(b.Edits) && !l.editing:
		e.labTab(true)
	case pt.In(b.Secondary):
		e.labSecondary()
	case pt.In(b.Action):
		e.labAction()
	case pt.In(b.Copy):
		e.copyLab()
	case pt.In(b.Back):
		e.labTab(len(l.plan.Alternatives) > 0)
	case l.sweep && !l.editing && pt.In(b.Detail):
		band := b.RangeStrip(e.labPacket())
		if pt.In(band) {
			e.chooseLab(((pt.X-band.Min.X+1)*len(l.reports) - 1) / band.Dx())
		}
	case pt.In(b.List):
		m := e.labPacket()
		i := m.First + (pt.Y-b.List.Min.Y)/ui.LabRowHeight
		if i < len(m.Rows) {
			if l.editing && !m.Reviewing {
				l.attach = !l.attach
				l.notice = ""
				return
			}
			e.chooseLab(i)
		}
	}
}
