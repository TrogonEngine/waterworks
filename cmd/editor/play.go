package main

import (
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"uuid"

	"github.com/trogonengine/waterworks/cmd/internal/roomview"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// The editor owns the main document and its preview proxies. Play owns
// a separate session, its own clock, inputs, tasks and transient meshes.
type play struct {
	original        map[uuid.UUID]bool
	selected        []uuid.UUID
	focus           vec
	levers          *faultLevers
	sim             *session.Session
	prefs           settings.Preferences
	view            *core.World
	room            roomview.View
	ejected, paused bool
	failure         error
}

func (e *editor) startPlay() error {
	if e.play != nil {
		return errors.New("already playing")
	}
	sources, err := e.levelSources()
	if err != nil {
		return err
	}
	if err := e.saveWorkspace(); err != nil {
		return err
	}
	sources.Cache = &e.stockCache
	p := &play{prefs: settings.Defaults("en")}
	p.sim, err = session.NewLevel(1, p.prefs, sources)
	if err != nil {
		return err
	}
	e.play = p
	ready := false
	defer func() {
		if !ready {
			_ = e.stopPlay()
		}
	}()
	if err := p.sim.ObserveScripts(&e.monitor); err != nil {
		return err
	}
	if err := p.sim.UseWindowDriver(); err != nil {
		return err
	}
	p.view, err = e.view.App().CreateWorld(core.WorldConfig{Name: "play.preview", Mode: core.WorldEdit})
	if err != nil {
		return err
	}
	v, _ := world.StoreOf(p.view)
	if err := p.room.Build(v, p.sim.Blocks()); err != nil {
		return err
	}
	if err := p.room.ApplyLights(v, sources); err != nil {
		return err
	}
	if e.debugLevers {
		if err := p.addLevers(v); err != nil {
			return err
		}
	}
	// The presentation world has its own generated IDs for level geometry.
	// Never keep a proxy or streamed prefab as a new authored object.
	p.original = make(map[uuid.UUID]bool, v.Len())
	for i := range v.Len() {
		p.original[v.ID(v.At(i))] = true
	}
	if stock := p.sim.Inventory(); stock != nil {
		for i, rack := range stock.Racks {
			p.original[rack.ID] = true
			for j, shelf := range stock.Shelves[i] {
				p.original[shelf.ID] = true
				for _, item := range stock.Bottles[i][j] {
					p.original[item.ID] = true
				}
			}
		}
	}
	if e.setView != nil {
		e.setView(p.view.Name())
	}
	ready = true
	e.status = "Play    /    WASD to move    E to interact    Q drop    F6 pause    F8 eject    Shift F5 stop"
	e.layer = nil

	return nil
}
func (e *editor) stopPlay() error {
	p := e.play
	if p == nil {
		return nil
	}
	e.play = nil
	e.pending = nil
	if e.win != nil {
		e.win.SetPointerLocked(false)
	}
	p.room.Close()
	err := p.sim.Close()
	if e.setView != nil {
		e.setView(e.view.Name())
	}
	if p.view != nil && p.view.Alive() {
		err = errors.Join(err, p.view.App().DestroyWorld(p.view))
	}
	if e.view != nil && e.view.Alive() {
		e.refresh()
	}
	e.status = "Stopped    /    Edit history retained"
	e.browser.page.status = e.status
	e.layer = nil
	return err
}
func (e *editor) Shutdown(*core.App) error {
	if e.lab != nil {
		e.dock = e.lab.dock
	}
	err := errors.Join(e.stopPlay(), e.browser.close(), e.shutdownLab())
	if e.ready {
		err = errors.Join(err, e.saveWorkspace())
	}
	return err
}

func (e *editor) posePlay(ctx *core.SystemCtx, w *core.World, st world.Store) {
	p := e.play
	if p == nil || p.failure != nil || w != p.view {
		return
	}
	feet := p.sim.Position()
	eye, rot := p.sim.Camera(feet, 0, 0)
	if p.ejected {
		rot = e.cameraRotation()
		eye = rot.Rotate(vec{0, 0, e.distance}).Add(p.focus).Add(vec{0, .85, 0})
	}
	p.room.Pose(ctx, st, p.sim, feet, p.sim.TenderPosition(), eye, rot)
}

func (p *play) guard(step func() error) {
	if p.failure != nil || p.paused {
		return
	}
	defer func() {
		if v := recover(); v != nil {
			p.failure = fmt.Errorf("Play paused: %v\n%s", v, debug.Stack())
			p.paused = true
		}
	}()
	if err := step(); err != nil {
		p.failure = err
		p.paused = true
	}
}

func (e *editor) drivePlay() {
	p := e.play
	if p == nil {
		return
	}
	for _, f := range e.pending {
		f.Tick = p.sim.Tick() + 1
		p.guard(func() error {
			if f.Interact && p.levers != nil {
				if err := p.triggerLever(); err != nil {
					return err
				}
			}
			return p.sim.Step(f)
		})
	}
	e.pending = e.pending[:0]
	if p.failure == nil {
		p.room.Stream(p.view, p.sim, func(err error) { p.failure = err; p.paused = true })
	}
	if p.failure != nil && e.status != p.failure.Error() {
		e.status = p.failure.Error()
		fmt.Fprintln(os.Stderr, e.status)
		e.layer = nil
	}
	if e.win != nil {
		e.win.SetPointerLocked(e.win.Focused() && (e.navigation != nil || !p.ejected && !p.paused && e.menu.group == ""))
	}

}
