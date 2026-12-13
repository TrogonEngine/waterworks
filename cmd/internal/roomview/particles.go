package roomview

import (
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/scenerender"
	"github.com/trogonengine/trogon/plugins/particles"
	"github.com/trogonengine/waterworks/game/session"
)

// InstallPresentation appends after scene extraction and before publication.
// A paused simulation keeps a fixed phase even while the viewport redraws.
func InstallPresentation(a *core.App, active func() (*View, *session.Session), fail func(error)) error {
	return a.AddSystem(core.PostUpdate, core.System{Name: "roomview.presentation", After: []string{scenerender.SystemExtract}, Before: []string{render.SystemPublish}, WritesRes: core.Types(core.T[*gfx.Packets](), core.T[gfx.Renderer]()), Run: func(ctx *core.SystemCtx) {
		view, sim := active()
		if sim == nil {
			return
		}
		pk := ctx.MustResource[*gfx.Packets]()
		if !pk.Extract(ctx.Time()) || len(pk.Back().Views) == 0 {
			return
		}
		r := ctx.MustResource[gfx.Renderer]()
		if err := view.actors.load(r); err != nil {
			fail(err)
			return
		}
		cullRoomLights(pk.Back(), sim.Position())
		view.trim.insert(pk.Back())
		view.stock.insertSigns(pk.Back())
		view.irradiance(pk.Back(), r, sim.Position())
		if err := view.entry.draw(pk.Back(), r, sim.Position(), sim.Hall().Powered); err != nil {
			fail(err)
			return
		}
		if err := view.maps.draw(pk.Back(), r, sim.Position()); err != nil {
			fail(err)
			return
		}
		view.actors.append(pk.Back(), sim, ctx.Time().Alpha, true)
		view.depot.append(pk.Back(), &view.actors, sim, true)
		if session.InYard(sim.Position()) && pk.Back().Sun.ShadowDistance > 0 {
			// Cascades reach 60 m in the yard and the scene's 28 m indoors.
			pk.Back().Sun.ShadowDistance = yardShadowDistance
		}
		if view.hub.active {
			pk.Back().Billboards = append(pk.Back().Billboards, view.glass...)
		}
		appendParticles(pk.Back(), sim)
	}})
}

func appendParticles(p *gfx.FramePacket, s *session.Session) {
	pos, t := s.Position(), s.SimulationTick()
	if session.InYard(pos) {
		appendSpray(p, s)
		return
	}
	if pos[2] < -46.5 && pos[0] > -4.2 && s.DepotLoaded() {
		appendVents(p, t)
		return
	}
	if pos[2] > -4 || pos[2] < -44.5 || pos[0] < -12 || pos[0] > 12 {
		return
	}
	if pos[2] > -24.4 {
		for i, origin := range [...]point{{-1, 2, -9}, {1.5, .6, -14}, {-.55, -.4, -19}} {
			e := particles.Emitter{ID: uint32(i + 1), Count: 20, Lifetime: 51, Origin: origin, Spread: point{.13, .02, .08}, Velocity: point{0, -.3, 0}, Acceleration: point{0, -9.8, 0}, Start: [2]float32{.013, .028}, End: [2]float32{.01, .085}, Color: [4]float32{.63, .88, 1, .75}}
			e.Append(p, t, 0)
		}
		return
	}
	for i := range 4 {
		e := particles.Emitter{ID: uint32(i + 4), Count: 150, Lifetime: 481, Origin: point{float32(i)*5 - 7.5, -1, -35}, Spread: point{1, 2.5, 2}, Jitter: point{.05, .06, .03}, Start: [2]float32{.014, .014}, End: [2]float32{.018, .018}, Color: [4]float32{1.2, 1, .73, .55}}
		e.Append(p, t, 0)
	}
	if s.Hall().Pumps {
		steam := particles.Emitter{ID: 8, Count: 300, Lifetime: 151, Origin: point{6.74, -1.02, -32.46}, Velocity: point{.29, 1.1, .15}, Jitter: point{.27, .35, .26}, Acceleration: point{-.2, .15, 0}, Start: [2]float32{.055, .06}, End: [2]float32{.45, .39}, Color: [4]float32{.78, .86, .94, .065}}
		steam.Append(p, t, 0)
	}
}

// From the entry and stair the pump hall walls hide the side rooms.
// Lights whose entire range falls outside the hall cannot contribute
// here, and would otherwise need their own shadow passes.
func cullRoomLights(p *gfx.FramePacket, feet point) {
	if feet[2] < -24.4 || feet[0] < -4.2 || feet[0] > 4.2 {
		return
	}
	kept := p.Lights[:0]
	for _, l := range p.Lights {
		if l.Position[2]+l.Range < -44.5 || l.Position[2] < -24.4 && (l.Position[0]-l.Range > 12 || l.Position[0]+l.Range < -12) {
			continue
		}
		kept = append(kept, l)
	}
	p.Lights = kept
}
