package main

import (
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/trogonengine/trogon/agents/proposal"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
)

func (l *playtestLab) logEvent(text string) {
	line := time.Now().Format("15:04:05") + "   /   " + text
	l.trace = append([]string{line}, l.trace[:min(63, len(l.trace))]...)
	l.feedScroll = 0
}

func (e *editor) selectModel(claude bool) {
	l := e.lab
	if l.done != nil || len(l.plan.Alternatives) > 0 {
		return
	}
	e.useClaude = claude
	if claude {
		l.model, l.provider, l.available = "Claude Code", proposal.ClaudeCode{}, proposal.ClaudeAvailable()
	} else {
		l.model, l.provider, l.available = "Codex", proposal.Codex{}, proposal.CodexAvailable()
	}
	l.notice = ""
	state := " · CLI found"
	if !l.available {
		state = " · CLI unavailable"
	}
	l.logEvent(l.model + state)
	e.layer = nil
}

func (e *editor) openMission(focus bool) {
	if e.lab == nil {
		e.openLab()
	}
	if e.lab == nil {
		return
	}
	l := e.lab
	l.mission = true
	l.focus = focus && !l.preview && l.done == nil
	e.dock.Left = 0
	e.dock.Bottom = 2150
	e.layer = nil
}

func (e *editor) showLabDrawer() {
	l := e.lab
	l.mission = false
	l.focus = false
	e.dock = l.dock
	e.layer = nil
}

func (e *editor) missionPacket(m *ui.Lab) {
	l := e.lab
	a := &ui.Mission{Focus: l.focus, Attach: l.attach, Auto: l.auto, Tab: l.tab, Target: "No selection", Result: l.summary, Status: "Open lab for details"}
	m.Mission = a
	for _, h := range e.axes() {
		if h.Visible {
			a.Pivot = image.Pt(int(h.From[0]), int(h.From[1]))
			break
		}
	}
	v := l.field.history[l.field.cursor]
	m.Prompt, m.Caret, m.Anchor = v.text, v.caret, v.anchor
	if e.selected >= 0 && e.selected < len(e.rows) {
		a.Target = e.rows[e.selected].name
	}
	var evidence []string
	if len(l.reports) > 0 {
		r := l.reports[l.index]
		a.HasResult = r.evidence != ""
		if a.HasResult {
			a.Result = r.row.Status + "  ·  " + r.row.Name
			a.Failure = r.row.Status == "FAIL" || r.row.Status == "MISS"
			a.Status = l.summary
			evidence = r.detail
			if r.diagnosis != "" {
				evidence = append([]string{r.author + " analysis · " + r.diagnosis}, r.detail...)
			}
		}
	}
	if l.progress != nil {
		m.Summary = l.current.label
		a.Result = l.current.label
		a.Status = "Running locally"
		if n := len(l.current.rows); n > 0 {
			a.Status = l.current.rows[n-1].Name
		}
	}
	var feed []string
	switch l.tab {
	case 0:
		feed = l.trace
	case 1:
		feed = evidence
		if len(feed) == 0 {
			feed = []string{"Run a suite or sweep the player’s step height."}
		}
	case 2:
		if m.Reviewing {
			feed = m.Details
		} else {
			feed = []string{"No pending change. Select an entity and describe an edit above."}
		}
	}
	if l.progress != nil {
		feed = nil
		for i := len(l.current.rows) - 1; i >= 0; i-- {
			r := l.current.rows[i]
			feed = append(feed, r.Status+"   /   "+r.Name+"   ·   "+r.Value)
		}
		if len(feed) == 0 {
			feed = []string{l.notice}
		}
	}
	a.Trace = wrapLab(feed, max(12, (e.width-75)/8))
	_, _, h := e.dock.Sizes(e.width, e.height)
	offset := min(l.feedScroll, max(0, len(a.Trace)-max(1, (h-78)/21)))
	a.Trace = a.Trace[offset:]
	if l.notice == "" {
		m.Notice = "Propose sends your goal and selection to " + l.model + ".   ·   Esc returns to manual editing."
		if !l.available {
			m.Notice = l.model + " unavailable. Install the CLI and sign in."
		}
		if l.attach {
			m.Notice = "Propose includes the selected test result.   ·   Ask sends only that result."
		}
		if m.Reviewing {
			m.Notice = "Review the changes below. Apply creates one undoable edit."
		}
	}
}

func (e *editor) missionKey(k chord) {
	l := e.lab
	e.layer = nil
	switch k.key {
	case platform.KeyLeftControl, platform.KeyRightControl, platform.KeyLeftShift, platform.KeyRightShift:
		return
	}
	if k.key == platform.KeyEscape {
		if l.focus {
			l.focus = false
			return
		}
		e.closeLab()
		return
	}
	if k == ctrl(platform.KeyG) {
		e.showLabDrawer()
		return
	}
	if l.done != nil {
		return
	}
	if k == ctrl(platform.KeyK) {
		l.focus = len(l.plan.Alternatives) == 0
		return
	}
	if l.focus {
		if k.key == platform.KeyEnter {
			l.focus = false
			return
		}
		l.field.editKey(k)
		l.notice = l.field.message
		return
	}
	switch k.key {
	case platform.KeyUp, platform.KeyDown:
		if !l.editing && (len(l.reports) == 0 || l.reports[l.index].evidence == "") {
			if k.key == platform.KeyUp {
				e.chromeCommand("edit.previous")
			} else {
				e.chromeCommand("edit.next")
			}
			return
		}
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
		if !l.editing {
			l.tab = 1
		}
	case platform.KeyPageUp:
		l.feedScroll = max(0, l.feedScroll-3)
	case platform.KeyPageDown:
		l.feedScroll += 3
	case platform.KeyEnter:
		if !l.editing {
			e.labPrimary()
		}
	default:
		if len(l.plan.Alternatives) == 0 {
			for _, c := range commands {
				if c.binding == k && (c.group == "Tools" || c.id == "view.focus" || c.id == "view.left" || c.id == "view.right") {
					e.execute(c)
					return
				}
			}
			e.closeLab()
			e.shortcut(k)
		}
	}
}

func (e *editor) missionClick(pt image.Point, input press) {
	l := e.lab
	p := ui.Editor{Width: e.width, Height: e.height, Dock: e.dock, Menu: e.menuPacket()}
	b, c := p.MissionControls(), p.Controls()
	reviewing := len(l.plan.Alternatives) > 0
	if pt.In(b.Submit) && l.done != nil {
		e.labPrimary()
		return
	}
	if l.done != nil {
		return
	}
	l.focus = false
	for i, r := range b.Tabs {
		if pt.In(r) {
			l.tab = i
			l.feedScroll = 0
			return
		}
	}
	switch {
	case pt.In(c.Playtests) || pt.In(b.Detail):
		e.showLabDrawer()
	case pt.In(b.Goal):
		l.focus = !reviewing
	case pt.In(b.Auto):
		l.auto = !l.auto
	case reviewing:
		switch {
		case pt.In(b.Accept):
			e.labAction()
			l.tab = 0
		case pt.In(b.Reject):
			e.labTab(false)
			l.logEvent("Discarded preview")
			l.tab = 0
		case pt.In(b.Prev):
			e.chooseLab(l.choice - 1)
		case pt.In(b.Next):
			e.chooseLab(l.choice + 1)
		case pt.In(b.Compare):
			e.compareLab()
		case pt.In(b.Original):
			e.labSecondary()
		}
	case pt.In(b.Codex), pt.In(b.Claude):
		e.selectModel(pt.In(b.Claude))
	case pt.In(b.Hierarchy):
		e.closeLab()
	case pt.In(b.Assets):
		e.closeLab()
		e.browser.open = true
		e.showAssets(0)
	case pt.In(b.Submit):
		if strings.TrimSpace(l.field.history[l.field.cursor].text) == "" {
			l.focus = true
			l.notice = "Describe a change to the selected entity first."
			return
		}
		attach := l.attach
		e.labTab(true)
		if !l.editing {
			return
		}
		l.attach = attach
		e.labPrimary()
		if l.done == nil {
			l.editing = false
		}
	case pt.In(b.Run), pt.In(b.Sweep):
		e.labTab(false)
		e.runLab(pt.In(b.Sweep))
	case pt.In(b.Attach):
		if len(l.reports) > 0 && l.reports[l.index].evidence != "" {
			l.attach = !l.attach
			l.notice = ""
		}
	case pt.In(b.Result):
		e.showLabDrawer()
	case pt.In(b.Explain):
		l.editing = false
		e.labAction()
	case pt.In(b.Left) || pt.In(b.Bottom):
		return
	case pt.In(e.dock.Viewport(e.width, e.height)):
		e.editorInput(input)
	case pt.Y >= ui.EditorTop && pt.Y < ui.ViewTop && pt.X < e.dock.Viewport(e.width, e.height).Max.X:
		// Hit-test the visible toolbar before restoring a custom manual dock.
		e.chromeClick(input.event.Kind, pt.X, pt.Y)
	default:
		e.closeLab()
		e.handlePress(input)
	}
}

func (e *editor) missionScroll(pt image.Point, delta int) {
	l := e.lab
	_, _, h := e.dock.Sizes(e.width, e.height)
	if pt.Y >= e.height-h {
		l.feedScroll = max(0, l.feedScroll+delta)
		return
	}
	if l.done != nil {
		return
	}
	if pt.In(e.dock.Viewport(e.width, e.height)) && !l.preview {
		e.distance = min(45, max(2, e.distance+float32(delta)))
		e.refresh()
	} else if !l.editing {
		e.chooseLab(l.index + delta)
		l.tab = 1
	}
}

func (l *playtestLab) completed(r labResult) {
	switch {
	case r.err != nil:
		l.logEvent(r.err.Error())
		l.tab = 0
	case r.comparison != nil:
		l.logEvent("Compared original and proposal")
		l.tab = 2
	case r.diagnosis != "":
		l.logEvent(l.model + " reviewed the selected result")
		l.tab = 1
	case len(r.plan.Alternatives) > 0:
		l.logEvent(fmt.Sprintf("%s returned %d proposal(s)", l.model, len(r.plan.Alternatives)))
		l.tab = 2
	default:
		l.logEvent(r.summary)
		l.tab = 1
	}
}
