package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/pprof"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/scenerender"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// A route probe observes each completed simulation tick and requests a
// presentation frame by returning true. Endpoint captures leave it nil.
type routeProbe func(uint64, session.Hall) bool

// routeHost drives the game's actual presentation world at a fixed endpoint.
// Offscreen measurements exclude simulation, windowing and UI.
type routeHost struct {
	core.BasePlugin
	file            string
	streaming       bool
	probe           routeProbe
	every           uint64 // draw the whole route, one tick in this many
	profile         string // CPU profile of the route, for cmd/pgo
	presentationErr error
	sim             *session.Session
	view            roomview.View
}

func (*routeHost) ID() string                  { return "headless.route" }
func (*routeHost) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (h *routeHost) Build(a *core.App) error {
	if err := roomview.InstallPresentation(a, func() (*roomview.View, *session.Session) { return &h.view, h.sim }, func(err error) { h.presentationErr = err }); err != nil {
		return err
	}
	return a.MustResource[world.Systems]().AddSystem(core.PostUpdate, world.System{
		Decl:    core.System{Name: "headless.route.pose", Before: []string{"world.propagate_edit", scenerender.SystemExtract}, Writes: core.Types(core.T[world.Transform](), core.T[gfx.SceneLight](), core.T[gfx.MeshInstance]())},
		Derived: true, Run: func(ctx *core.SystemCtx, w *core.World, st world.Store) {
			if h.sim == nil || w.Name() != "route" {
				return
			}
			feet := h.sim.Position()
			eye, rot := h.sim.Camera(feet, 0, 0)
			h.view.Pose(ctx, st, h.sim, feet, h.sim.TenderPosition(), eye, rot)
		},
	})
}
func (h *routeHost) Shutdown(*core.App) error {
	h.view.Close()
	if h.sim != nil {
		return h.sim.Close()
	}
	return nil
}

func (h *routeHost) capture(app *core.App, r *render.Renderer, _, _ uint32) (*gfx.FramePacket, error) {
	f, err := os.Open(h.file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		return nil, err
	}
	newSession := session.New
	if h.streaming {
		newSession = session.NewStreaming
	}
	h.sim, err = newSession(sc.Seed, settings.Defaults("en"))
	if err != nil {
		return nil, err
	}
	if err = h.sim.UseWindowDriver(); err != nil {
		return nil, err
	}
	wd, err := app.CreateWorld(core.WorldConfig{Name: "route", Mode: core.WorldEdit})
	if err != nil {
		return nil, err
	}
	st, _ := world.StoreOf(wd)
	if err = h.view.BuildSession(st, h.sim); err != nil {
		return nil, err
	}
	step := h.sim.Step
	if h.every > 0 {
		step = func(f session.Frame) error {
			if err := h.sim.Step(f); err != nil || h.sim.Tick()%h.every != 0 {
				return err
			}
			var streamErr error
			h.view.Stream(wd, h.sim, func(err error) { streamErr = err })
			return errors.Join(app.Frame(time.Second/60), h.presentationErr, streamErr)
		}
	}
	if h.probe != nil {
		step = func(f session.Frame) error {
			if err := h.sim.Step(f); err != nil {
				return err
			}
			if h.probe(h.sim.Tick(), h.sim.Hall()) {
				return errors.Join(app.Frame(time.Second/60), h.presentationErr)
			}
			return nil
		}
	}
	if h.profile != "" {
		out, err := os.Create(h.profile)
		if err != nil {
			return nil, err
		}
		defer out.Close()
		if err := pprof.StartCPUProfile(out); err != nil {
			return nil, err
		}
	}
	pilot := autopilot.Offline(h.sim, step)
	err = pilot.Run(sc, false)
	if h.profile != "" {
		pprof.StopCPUProfile()
	}
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(60 * time.Second)
	if r.Caps().Backend == gfx.BackendSoftware {
		ctx, cancel := context.WithDeadline(context.Background(), deadline)
		defer cancel()
		if err := h.view.PrepareMaps(ctx, r, h.sim); err != nil {
			return nil, err
		}
	}
	var streamErr error
	var scratch gfx.FramePacket
	for time.Now().Before(deadline) {
		h.view.Stream(wd, h.sim, func(err error) { streamErr = err })
		if err = errors.Join(app.Frame(time.Second/60), h.presentationErr); err != nil || streamErr != nil {
			return nil, errors.Join(err, streamErr)
		}
		if h.view.Streaming(h.sim) {
			continue
		}
		scratch.Reset()
		pending, err := app.MustResource[gfx.SceneExtractor]().ExtractWorld(wd, &scratch)
		if err != nil {
			return nil, err
		}
		if pending == 0 {
			if err = errors.Join(app.Frame(time.Second/60), h.presentationErr); err != nil {
				return nil, err
			}
			if pk, ok := app.MustResource[*gfx.Packets]().Front(); ok && len(pk.Views) == 1 && len(pk.Instances) > 0 {
				return pk, nil
			}
		}
		time.Sleep(time.Millisecond)
	}
	return nil, fmt.Errorf("route %s: view or mesh uploads did not settle", sc.Name)
}
