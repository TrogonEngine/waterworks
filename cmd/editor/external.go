package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/editor/checkout"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/trogon/editor/merge"
)

type diskChange struct {
	source                   document.Source
	digest                   [32]byte
	failure                  string
	gitPair                  bool
	sidecarSize, sidecarTime int64
}

// Hash only open scene files. A second identical observation groups
// renames, including branch switches that touch several rooms. Discard
// partial observations while the index is locked.
type sceneMonitor struct {
	previous, delivered []diskChange
	buffer              []byte
}

func (m *sceneMonitor) scan(sources []document.Source) ([]diskChange, error) {
	if m.buffer == nil {
		m.buffer = make([]byte, 64<<10)
	}
	var changes []diskChange
	for _, src := range sources {
		c := diskChange{source: src}
		info, err := os.Lstat(src.Path + merge.GitSidecarSuffix)
		if err == nil {
			c.gitPair = true
			c.sidecarSize, c.sidecarTime = info.Size(), info.ModTime().UnixNano()
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		dir := filepath.Dir(src.Path)
		if err := checkout.Check(dir, false); err != nil {
			m.previous = nil
			return nil, err
		}
		// A Git pair is reviewable between steps of a rebase. Ordinary
		// automatic reloads still wait for the whole operation to finish.
		if !c.gitPair {
			if err := checkout.Check(dir, true); errors.Is(err, checkout.ErrBusy) {
				continue
			} else if err != nil {
				return nil, err
			}
		}
		file, err := os.Open(src.Path)
		if err == nil {
			h := sha256.New()
			_, err = io.CopyBuffer(h, struct{ io.Reader }{file}, m.buffer)
			file.Close()
			c.digest = [32]byte(h.Sum(nil))
		}
		if err != nil {
			c.failure = err.Error()
		}
		if c.gitPair || c.failure != "" || c.digest != src.Base {
			changes = append(changes, c)
		}
	}
	if !slices.Equal(changes, m.previous) {
		m.previous = changes
		m.delivered = nil
		return nil, nil
	}
	if slices.Equal(changes, m.delivered) {
		return nil, nil
	}
	return changes, nil
}

func (e *editor) watchScenes(a *core.App) error {
	group, err := a.NewTaskGroup("editor.checkout", nil)
	if err != nil {
		return err
	}
	return group.Go("open scenes", func(ctx context.Context) error {
		timer := time.NewTicker(750 * time.Millisecond)
		defer timer.Stop()
		var m sceneMonitor
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-timer.C:
			}
			var sources []document.Source
			err := a.Do(ctx, func() error {
				for _, d := range e.sceneDocuments() {
					sources = append(sources, d.Source())
				}
				return nil
			})
			if err != nil {
				continue
			}
			changes, err := m.scan(sources)
			if errors.Is(err, checkout.ErrBusy) {
				continue
			}
			if err != nil {
				message := err.Error()
				_ = a.Post(func() {
					if e.status != message {
						e.status = message
						e.layer = nil
					}
				})
				continue
			}
			if len(changes) == 0 {
				continue
			}
			err = a.Do(ctx, func() error { return e.reviewExternal(changes) })
			if err == nil {
				m.delivered = changes
			}
		}
	})
}

type checkoutView struct {
	docs  []*document.Document
	start int
}

func (v *checkoutView) packet() *ui.CheckoutPanel {
	p := &ui.CheckoutPanel{Start: v.start, Total: len(v.docs)}
	for _, d := range v.docs[v.start:min(v.start+8, len(v.docs))] {
		p.Documents = append(p.Documents, d.World().Name())
	}
	return p
}

// readyForExternal returns checkout.ErrBusy while the human is in the middle
// of something that a reloaded document would pull away.
func (e *editor) readyForExternal() error {
	// A passive start screen must not defer checkout review indefinitely.
	if l := e.lab; l != nil && l.mission && !l.focus && !l.editing && l.done == nil && !e.viewportGesture() && e.pendingPick == nil {
		e.closeLab()
	}
	if e.lab != nil || e.drag != nil || e.browser.drag != nil || e.box != nil || e.navigation != nil || e.rowDrag != nil || e.number != nil || e.fields != nil || e.mat != nil || e.play != nil || e.split.part != 0 || e.menu.group != "" || e.conflict != nil || e.checkout != nil || len(e.reports) > 0 {
		return checkout.ErrBusy
	}
	return nil
}

func (e *editor) reviewExternal(changes []diskChange) error {
	if len(changes) == 0 {
		return nil
	}
	if err := e.readyForExternal(); err != nil {
		return err
	}
	open := map[document.Source]*document.Document{}
	for _, d := range e.sceneDocuments() {
		open[d.Source()] = d
	}
	for _, c := range changes {
		if open[c.source] == nil {
			return document.ErrExternal
		}
		if err := checkout.Check(filepath.Dir(c.source.Path), !c.gitPair); err != nil {
			return err
		}
	}
	var dirty []*document.Document
	var failure error
	var conflict *document.Conflict
	reloaded := 0
	for _, c := range changes {
		d := open[c.source]
		if c.failure != "" {
			failure = errors.New(c.failure)
			continue
		}
		if c.gitPair {
			err := d.InspectGitConflict()
			var pair *document.Conflict
			if errors.As(err, &pair) {
				conflict = pair
				dirty = append(dirty, d)
			} else if err != nil {
				failure = err
			}
			continue
		}
		err := d.InspectExternal(c.digest)
		if errors.Is(err, checkout.ErrBusy) {
			return err
		}
		if err != nil && !errors.As(err, &conflict) {
			failure = err
			continue
		}
		if d.Dirty() {
			dirty = append(dirty, d)
			continue
		}
		reloaded++
		if d == e.doc {
			e.refresh()

		}
	}
	e.layer = nil
	switch {
	case failure != nil:
		e.status = failure.Error()
	case len(dirty) == 1 && conflict != nil && strings.HasPrefix(conflict.Fields[0].Path, "/git/"):
		e.conflict = &conflictView{docs: dirty, choices: make(map[*document.Document]document.Resolution), current: conflict}
		e.status = conflict.Error()
	case len(dirty) > 1 || conflict != nil:
		e.checkout = &checkoutView{docs: dirty}
		e.status = "External changes    /    Review before saving"
	case len(dirty) == 1:
		e.status = "Independent disk edits    /    Save to merge " + dirty[0].World().Name()
	default:
		e.status = fmt.Sprintf("Reloaded %d scene(s)    /    Undo stops at the external change", reloaded)
	}
	return nil
}

func (e *editor) checkoutKey(k chord) {
	e.layer = nil
	v := e.checkout
	switch k.key {
	case platform.KeyEscape:
		e.checkout = nil
		e.status = "Review deferred    /    Save to merge"
	case platform.KeyDown:
		v.start = min(max(0, len(v.docs)-8), v.start+1)
	case platform.KeyUp:
		v.start = max(0, v.start-1)
	case platform.KeyEnter:
		e.checkout = nil
		err := document.SaveAll(v.docs)
		var c *document.Conflict
		if errors.As(err, &c) {
			e.conflict = &conflictView{docs: v.docs, choices: make(map[*document.Document]document.Resolution), current: c}
		}
		if err != nil {
			e.status = err.Error()
			return
		}
		e.status = "Merged and saved reviewed scenes"
		e.refresh()
	}
}
