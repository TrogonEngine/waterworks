package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/trogonengine/trogon/contracts/ui"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/proposal"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/cmd/internal/traversal"
	"github.com/trogonengine/waterworks/game/rooms"
)

type labProgress struct {
	label string
	rows  []ui.LabRow
}

// Workers publish immutable row snapshots. Only presentation updates can
// be dropped when rendering falls behind, never the final report.
func (l *playtestLab) track(label string) func(string, ui.LabRow) {
	changes := make(chan labProgress, 8)
	l.progress = changes
	l.current = labProgress{label: label}
	var rows []ui.LabRow
	return func(label string, row ui.LabRow) {
		rows = append(rows, row)
		select {
		case changes <- labProgress{label, rows}:
		default:
		}
	}
}

type labReport struct {
	author              string
	row                 ui.LabRow
	evidence, diagnosis string
	detail              []string
}

type labResult struct {
	err                error
	reports            []labReport
	summary, diagnosis string
	plan               proposal.Plan
	comparison         []string
}

// A reply belongs to one job. Closing the panel or cancelling discards its
// channel so an old process can never update a new request or scene.
func (e *editor) startLabJob(label string, work func(context.Context) labResult) {
	l := e.lab
	if l.done != nil {
		return
	}
	if e.labJobs == nil {
		e.labJobs = core.NewTaskGroup(context.Background(), "editor.playtests", nil)
	}
	out := make(chan labResult, 1)
	ctx, cancel := context.WithCancel(context.Background())
	l.done, l.cancel, l.notice = out, cancel, label
	l.logEvent(label)
	l.tab = 0
	l.focus = false
	l.scroll = 0
	e.layer = nil
	if err := e.labJobs.Go("playtest", func(parent context.Context) error {
		stop := context.AfterFunc(parent, cancel)
		defer stop()
		defer cancel()
		result := labResult{err: errors.New("playtest worker stopped unexpectedly")}
		defer func() { out <- result }()
		result = work(ctx)
		return nil
	}); err != nil {
		l.stop()
		l.notice = err.Error()
	}
}

func (l *playtestLab) stop() {
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
	l.done = nil
	l.progress = nil
	l.current = labProgress{}
}

func (e *editor) shutdownLab() error {
	if e.lab != nil {
		e.lab.stop()
	}
	if e.labJobs != nil {
		return e.labJobs.Shutdown(3 * time.Second)
	}
	return nil
}

// Called only at a frame boundary, like manual scene commands.
func (e *editor) pollLab() {
	l := e.lab
	if l == nil {
		return
	}
	for len(l.progress) > 0 {
		l.current = <-l.progress
		e.layer = nil
	}
	var r labResult
	select {
	case r = <-l.done:
	default:
		return
	}
	l.stop()
	e.layer = nil
	l.notice = ""
	l.completed(r)
	l.scroll = 0
	switch {
	case r.err != nil:
		if l.mission && len(l.plan.Alternatives) == 0 {
			l.editing = false
		}
		l.notice = r.err.Error()
		if !l.editing && len(l.reports) == 0 {
			l.summary = "Playtest interrupted"
		}
	case r.comparison != nil:
		if err := e.checkProposalTarget(l.target); err != nil {
			l.notice = err.Error()
			return
		}
		l.comparisons[l.choice] = r.comparison
	case r.diagnosis != "":
		l.reports[l.index].diagnosis = r.diagnosis
		l.reports[l.index].author = l.model
	case len(r.plan.Alternatives) > 0:
		e.showPlan(r.plan)
		if l.auto && l.preview {
			e.compareLab()
		}
	default:
		l.summary, l.reports = r.summary, r.reports
		l.index = 0
		for i, v := range r.reports {
			if v.row.Status == "FAIL" || v.row.Status == "MISS" && i > 0 && r.reports[i-1].row.Status == "PASS" {
				l.index = i
				break
			}
		}
	}
}

func (e *editor) runLab(sweep bool) {
	l := e.lab
	level, err := e.levelSources()
	if err != nil {
		l.notice = err.Error()
		return
	}
	root := e.root
	var names []string
	if !sweep {
		names, err = playtest.Files(root)
		if err != nil {
			l.notice = err.Error()
			return
		}
	}
	l.attach = false
	l.sweep = sweep
	l.reports = nil
	l.index = 0
	l.summary = fmt.Sprintf("Running %d playtests…", len(names))
	if sweep {
		l.summary = "Testing 36 step heights on three routes…"
	}
	update := l.track(l.summary)
	e.startLabJob("Running locally on the open level", func(ctx context.Context) labResult {
		if sweep {
			r, err := measureHeights(ctx, level, "Level", update)
			if err != nil {
				return labResult{err: err}
			}
			return sweepReport(r)
		}
		cases, err := suite(ctx, root, level, names, "Level", update)
		if err != nil {
			return labResult{err: err}
		}
		return suiteReport(cases)
	})
}

type reportProgress func(string, ui.LabRow)

func measureHeights(ctx context.Context, level *rooms.Bundle, label string, update reportProgress) (traversal.Result, error) {
	return traversal.RunWithProgress(ctx, 20, 55, level, func(name string, runs int) {
		update(fmt.Sprintf("%s    /    %d of 216 runs", label, runs), ui.LabRow{Status: "DONE", Name: label + " · " + strings.ReplaceAll(name, "_", " "), Value: "72 runs"})
	})
}

func suite(ctx context.Context, root string, level *rooms.Bundle, names []string, label string, update reportProgress) ([]playtest.Case, error) {
	var cases []playtest.Case
	err := playtest.Run(ctx, root, level, names, func(c playtest.Case) {
		cases = append(cases, c)
		row := suiteReport([]playtest.Case{c}).reports[0].row
		row.Name = label + " · " + row.Name
		update(fmt.Sprintf("%s    /    %d of %d scenarios", label, len(cases), len(names)), row)
	})
	return cases, err
}

func suiteReport(cases []playtest.Case) labResult {
	var out labResult
	failed := 0
	for _, c := range cases {
		row := ui.LabRow{Name: c.Name, Value: fmt.Sprintf("Tick %d", c.Tick), Status: "PASS"}
		lines := []string{fmt.Sprintf("%s   /   Step %d   ·   %s", c.Name, c.Step, c.Action)}
		if c.Failure != "" {
			row.Status = "FAIL"
			failed++
			lines = append(lines, c.Failure)
			if c.Previous != "" {
				lines = append(lines, "Previous actions", c.Previous)
			}
		}
		lines = append(lines, fmt.Sprintf("Seed %d   ·   Tick %d   ·   Hash %s", c.Seed, c.Tick, c.Hash))
		if c.Failure == "" {
			lines = append(lines, "All steps completed.")
		}
		out.reports = append(out.reports, labReport{row: row, detail: lines, evidence: c.Evidence()})
	}
	out.summary = fmt.Sprintf("%d passed    /    %d failed", len(cases)-failed, failed)
	return out
}

func sweepReport(r traversal.Result) labResult {
	out := labResult{summary: r.Summary()}
	for cm := r.MinCM; cm <= r.MaxCM; cm++ {
		var samples []any
		hits := 0
		lines := []string{fmt.Sprintf("Step height %d cm   /   Seed %d", cm, r.Seed)}
		for _, route := range r.Routes {
			s := route.Samples[cm-r.MinCM]
			samples = append(samples, map[string]any{"route": route.Name, "goal": route.Goal, "sample": s})
			if s.Observed.Action == route.Goal {
				hits++
			}
			lines = append(lines, fmt.Sprintf("%s    %s  (goal %s)    rise %.2f m", strings.ReplaceAll(route.Name, "_", " "), s.Observed.Action, route.Goal, s.Observed.RiseM))
		}
		lines = append(lines, "Each route replayed twice with matching hashes.")
		evidence, _ := json.Marshal(map[string]any{"step_height_cm": cm, "summary": r.Summary(), "seed": r.Seed, "routes": samples, "level_hash": r.ContentHash})
		row := ui.LabRow{Name: fmt.Sprintf("%d cm", cm), Value: fmt.Sprintf("%d / %d goals", hits, len(r.Routes)), Status: "PASS"}
		if hits < len(r.Routes) {
			row.Status = "MISS"
		}
		out.reports = append(out.reports, labReport{row: row, detail: lines, evidence: string(evidence)})
	}
	return out
}

// Re-run both sides on fresh, independent snapshots. A comparison is never
// evidence about an untested alternative, even after toggling the preview.
func (e *editor) compareLab() {
	l := e.lab
	if len(l.plan.Alternatives) == 0 {
		return
	}
	before, err := e.levelSources()
	if err != nil {
		l.notice = err.Error()
		return
	}
	after, err := e.proposedLevel(l.target, l.plan.Alternatives[l.choice])
	if err != nil {
		l.notice = err.Error()
		return
	}
	root, sweep := e.root, l.sweep
	update := l.track("Testing original scene…")
	e.startLabJob("Testing original and proposed scenes locally…", func(ctx context.Context) labResult {
		if sweep {
			a, err := measureHeights(ctx, before, "Original", update)
			if err != nil {
				return labResult{err: err}
			}
			b, err := measureHeights(ctx, after, "Proposed", update)
			if err != nil {
				return labResult{err: err}
			}
			return labResult{comparison: []string{"Original    " + a.Summary(), "Proposed    " + b.Summary()}}
		}
		names, err := playtest.Files(root)
		if err != nil {
			return labResult{err: err}
		}
		a, err := suite(ctx, root, before, names, "Original", update)
		if err != nil {
			return labResult{err: err}
		}
		b, err := suite(ctx, root, after, names, "Proposed", update)
		if err != nil {
			return labResult{err: err}
		}
		return compareSuite(a, b)
	})
}

func compareSuite(a, b []playtest.Case) labResult {
	lines := []string{"Original    " + suiteReport(a).summary, "Proposed    " + suiteReport(b).summary}
	for i, v := range b {
		old := a[i]
		if old.ScenarioHash == "" || old.ScenarioHash != v.ScenarioHash {
			return labResult{err: errors.New("scenario changed during comparison, retry")}
		}
		switch {
		case old.Failure == "" && v.Failure != "":
			lines = append(lines, "Regression in "+v.Name+" · "+v.Failure)
		case old.Failure != "" && v.Failure == "":
			lines = append(lines, "Now passing · "+v.Name)
		case v.Failure != "":
			lines = append(lines, "Still failing · "+v.Name+" · "+v.Failure)
		}
	}
	return labResult{comparison: lines}
}
