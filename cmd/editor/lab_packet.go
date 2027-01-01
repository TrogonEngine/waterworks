package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/trogonengine/trogon/core/contracts/ui"
)

func (e *editor) labPacket() *ui.Lab {
	l := e.lab
	b := ui.LabBounds(e.width, e.height, l.editing)
	m := &ui.Lab{Editing: l.editing, Busy: l.done != nil, Provider: l.model, Available: l.available, CanApply: l.preview, Reviewing: len(l.plan.Alternatives) > 0,
		Primary: "Run suite", Secondary: "Sweep step height", Copy: "Copy evidence", Action: "Ask " + l.model + "",
		Context: fmt.Sprintf("%s   /   Revision %d   ·   Includes unsaved edits", filepath.Base(e.file), e.doc.Revision()),
		Summary: l.summary, Selected: l.index, Notice: "Local simulation   ·   Enter runs the suite", Sweep: l.sweep}
	if !l.editing {
		for _, r := range l.reports {
			m.Rows = append(m.Rows, r.row)
		}
		if len(l.reports) > 0 && l.reports[l.index].evidence != "" {
			r := l.reports[l.index]
			m.CanSend = true
			m.Details = r.detail
			m.Notice = "Ask " + l.model + " sends only the selected test result."
			if !l.available {
				m.Notice = l.model + " CLI unavailable. Copy evidence to review elsewhere."
			}
			if r.diagnosis != "" {
				m.Details = append([]string{r.author + " analysis", r.diagnosis, "Measured result"}, r.detail...)
			}
		} else if !m.Busy {
			m.Details = []string{"Test the current level", "Run every scenario or sweep 36 step heights to find where the player can climb stairs without bypassing the ledge."}
		}
	} else {
		v := l.field.history[l.field.cursor]
		m.Prompt, m.Caret, m.Anchor = v.text, v.caret, v.anchor
		m.Context = fmt.Sprintf("%s   /   Revision %d", l.target.Entity.Name, l.target.Revision)
		m.Primary, m.Secondary, m.Action, m.Copy = "Ask "+l.model+"", "Paste plan", "Apply edit", "Copy brief"
		m.Selected = l.choice
		m.Summary = "Request up to three alternatives"
		m.Notice = "Ask " + l.model + " sends this prompt and the selected entity."
		if !l.available {
			m.Notice = l.model + " CLI unavailable. Copy the brief and paste a JSON plan."
		}
		v0 := l.target.Entity
		m.Details = []string{"Selected entity", fmt.Sprintf("Position (m)    %v", v0.Position), fmt.Sprintf("Rotation (°)    %v", v0.Rotation), fmt.Sprintf("Scale    %v", v0.Scale), "Preview a change, test it, then decide whether to apply it."}
		if !m.Reviewing && len(l.reports) > 0 && l.reports[l.index].evidence != "" {
			r := l.reports[l.index]
			row := ui.LabRow{Name: r.row.Name, Status: "OFF", Value: "Attach"}
			if l.attach {
				row.Status = "ON"
				row.Value = "Remove"
				m.Notice = "Sends prompt, selected entity and attached test result."
			}
			m.Rows = []ui.LabRow{row}
			m.Summary = "Attach a test result to the prompt"
		}
		if m.Reviewing {
			m.Primary, m.Secondary = "Compare suite", "Show original"
			if l.sweep {
				m.Primary = "Compare heights"
			}
			if !l.preview {
				m.Secondary = "Show preview"
			}
			m.Summary = "Choose an alternative to preview"
			m.Notice = "Apply makes one undoable edit. Esc discards the preview."
			for i, a := range l.plan.Alternatives {
				row := ui.LabRow{Name: a.Title, Status: fmt.Sprintf("%02d", i+1)}
				if i == l.choice && l.preview {
					row.Status = "VIEW"
					row.Value = "Preview"
				}
				m.Rows = append(m.Rows, row)
			}
			m.Details = append([]string{}, l.comparisons[l.choice]...)
			m.Details = append(m.Details, l.changes...)
			m.Details = append(m.Details, l.plan.Alternatives[l.choice].Rationale)
		}
	}
	if m.Busy {
		m.Primary = "Cancel"
		if l.progress != nil && !l.mission {
			m.Rows = l.current.rows
			m.Selected = max(0, len(m.Rows)-1)
			m.Summary = l.current.label
			m.Details = []string{"Local simulation", "Each run uses a copy of the level. You can cancel without changing the open scene."}
			if l.sweep {
				m.Details = append(m.Details, "Each height is tested twice on the stairs, at the front of the ledge and along its side.")
			}
		}
	}
	if l.notice != "" {
		m.Notice = l.notice
	}
	if l.mission {
		e.missionPacket(m)
		return m
	}
	m.First = max(0, min(len(m.Rows)-b.Page(), m.Selected-b.Page()/2))
	m.Details = wrapLab(m.Details, max(8, (b.Detail.Dx()-26)/8))
	m.Scroll = max(0, min(l.scroll, len(m.Details)-b.Lines()))
	return m
}

func wrapLab(paragraphs []string, width int) []string {
	var lines []string
	for _, p := range paragraphs {
		line := ""
		for _, word := range strings.Fields(p) {
			if line != "" && utf8.RuneCountInString(line)+utf8.RuneCountInString(word)+1 > width {
				lines = append(lines, line)
				line = ""
			}
			r := []rune(word)
			for len(r) > width {
				lines = append(lines, string(r[:width]))
				r = r[width:]
			}
			if line != "" {
				line += " "
			}
			line += string(r)
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
