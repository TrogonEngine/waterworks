package main

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/assets"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/platform"
	viewui "github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/core/contracts/world"
	diag "github.com/trogonengine/diagnostics"
	audio "github.com/trogonengine/mixer"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/scenerender"
	"github.com/trogonengine/render/window"
	"github.com/trogonengine/text"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"github.com/trogonengine/waterworks/game/components"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"github.com/trogonengine/waterworks/game/sound"
	menu "github.com/trogonengine/waterworks/game/ui"
)

var objectives = []string{
	"dialogue.greeting", "hud.analyse", "hud.analysed", "hud.book", "hud.breaker",
	"hud.deliver", "hud.depot", "hud.dial", "hud.fuse", "hud.gallery",
	"hud.insert", "hud.lever", "hud.loading", "hud.maps", "hud.mapsLocked",
	"hud.north", "hud.pickup", "hud.reset", "hud.running", "hud.socket",
	"hud.solved", "hud.store", "hud.takeSample", "hud.valve", "hud.breakerClick",
	"hud.plateDown", "hud.plateUp", "hud.fuseTaken", "hud.fuseDropped", "hud.pumpsStart",
	"hud.sampleTaken", "hud.sampleAnalysed", "hud.switchClick", "hud.relays", "hud.galleryOpen",
	"hud.valveClick", "hud.gateOpen", "hud.boardLit", "hud.sealOpens", "hud.sealShut",
	"hud.sampleRejected", "hud.sampleReturned", "hud.returnSample",
}

type client struct {
	audioMode string
	loading   *startupLoad
	loader    roomLoader
	metrics   *diag.Plugin
	screen    viewui.Packet
	speech    hudCue
	caption   hudCue
	exit      hudExit
	view      *core.World
	core.BasePlugin
	buildLabel   string
	sound        *sound.Scene
	output       *audio.Output
	click        int
	app          *core.App
	window       *window.Plugin
	locale       *text.Catalog
	sim          *session.Session
	dev          *development
	choosePreset bool
	prefs        settings.Preferences
	appliedAA    string
	dir          string
	menu         menu.Menu
	menuActions  core.ActionSnapshot
	panel        viewui.PanelHost
	changed      bool
	err          error
	previous     mgl32.Vec3
	room         roomview.View
	hud          viewui.HUD
	prompts      input.Prompts
	prevTender   mgl32.Vec3
}

func (*client) ID() string { return "waterworks.client" }
func (*client) Requires() []core.Capability {
	return []core.Capability{platform.CapWindow, gfx.CapRenderer, world.Capability, assets.CapAssets}
}

func (c *client) Build(app *core.App) error {
	if err := components.Register(app); err != nil {
		return err
	}
	if err := roomview.InstallPresentation(app, func() (*roomview.View, *session.Session) { return &c.room, c.sim }, c.fail); err != nil {
		return err
	}
	c.app = app
	if err := input.InstallMenu(app, func() bool { return c.menu.Screen() != menu.Play }, &c.menuActions); err != nil {
		return err
	}
	if err := app.AddSystem(core.PreUpdate, core.System{Name: "client.hit", Run: func(*core.SystemCtx) {
		c.updateAudioState()
		c.click = -1
		if x, y, ok := app.Input().PendingClick(); ok {
			c.click = c.hitPanel(c.window, x, y)
		}
	}}); err != nil {
		return err
	}
	if err := app.AddSystem(core.FixedUpdate, core.System{
		Name: "client.controls", After: []string{input.SystemName},
		ReadsRes:  core.Types(core.T[*core.InputSnapshot](), core.T[*core.ActionSnapshot]()),
		WritesRes: core.Types(core.T[*core.ActionMap]()),
		Run:       c.tick,
	}); err != nil {
		return err
	}
	if err := app.AddSystem(core.Update, core.System{Name: "client.menu", WritesRes: core.Types(core.T[assets.Registry]()), Run: c.update}); err != nil {
		return err
	}
	systems := app.MustResource[world.Systems]()
	if err := systems.AddSystem(core.PostUpdate, world.System{Decl: core.System{
		Name: "client.camera", Before: []string{"world.propagate_edit", scenerender.SystemExtract}, Writes: core.Types(core.T[world.Transform](), core.T[gfx.SceneLight](), core.T[gfx.MeshInstance]()),
	}, Derived: true, Run: c.pose}); err != nil {
		return err
	}
	if err := app.AddSystem(core.Render, core.System{
		Name: "client.prompt", Before: []string{render.SystemDraw}, WritesRes: core.Types(core.T[gfx.Renderer]()),
		Run: func(ctx *core.SystemCtx) {
			c.metrics.MeasureUI(func() {
				renderer, ok := ctx.Resource[gfx.Renderer]()
				if !ok {
					return
				}
				if r, ok := renderer.(*render.Renderer); ok {
					if err := c.applyVideo(r); err != nil {
						c.fail(err)
						return
					}
				}
				if canvas, ok := renderer.(viewui.HUDCanvas); ok {
					c.drawHUD(canvas)
				}
			})
		},
	}); err != nil {
		return err
	}
	return app.AddSystem(core.Render, core.System{
		Name: "client.overlay", After: []string{render.SystemDraw},
		Run: func(*core.SystemCtx) {
			c.metrics.MeasureUI(func() { c.drawUI(c.window) })
		},
	})
}

func (c *client) applyVideo(r *render.Renderer) error {
	if c.appliedAA != c.prefs.AntiAliasing {
		if err := r.SetAntiAliasing(render.AntiAliasing(c.prefs.AntiAliasing)); err != nil {
			return err
		}
		c.appliedAA = c.prefs.AntiAliasing
	}
	return r.SetPreset(c.prefs.Preset)
}

func (c *client) Init(app *core.App) error {
	dev, ok := app.MustResource[gfx.Device]().(gfx.SurfaceDevice)
	if !ok {
		return fmt.Errorf("game needs a window surface")
	}
	if r, ok := app.MustResource[gfx.Renderer]().(*render.Renderer); ok {
		caps := r.Caps()
		c.menu.NoMSAA = caps.Backend == gfx.BackendSoftware
		if c.menu.NoMSAA && c.prefs.AntiAliasing == "msaa4x" {
			c.prefs.AntiAliasing = "auto"
		}
		if c.choosePreset {
			if caps.DeviceType == gfx.DeviceCPU || len(caps.BelowBaseline()) > 0 {
				c.prefs.Preset = "Low"
			}
		}
		if err := c.applyVideo(r); err != nil {
			return err
		}
		c.loading.keys = r.BuiltinKeys(dev.SurfaceFormat())
		c.loading.pipelines = r.Pipelines()
		c.loading.pipelines.Request(c.loading.keys...)
	}
	c.loading.registry = app.MustResource[assets.Registry]()
	w, err := app.CreateWorld(core.WorldConfig{Name: "view", Mode: core.WorldEdit})
	if err != nil {
		return err
	}
	st, _ := world.StoreOf(w)
	win, _ := app.Resource[platform.Window]()
	c.loadHUD(app.MustResource[*core.ActionMap](), win)
	c.previous = c.sim.Position()
	c.prevTender = c.sim.TenderPosition()
	c.view = w
	if err := c.room.BuildSession(st, c.sim); err != nil {
		return err
	}
	c.loader.group, err = app.NewTaskGroup("waterworks.rooms", nil)
	if err != nil {
		return err
	}
	group, err := app.NewTaskGroup("waterworks.audio", nil)
	if err != nil {
		return err
	}
	mixer, err := audio.NewSpatial(48000, 32, c.audioMode)
	if err != nil {
		return err
	}
	c.sound = sound.New(mixer)
	c.output = &audio.Output{Mixer: mixer, Device: withMenuAudio(playbackDevice())}
	c.updateAudioState()
	if err := c.dev.startMusic(group); err != nil {
		return err
	}
	return group.Go("output", c.output.Run)
}

func (c *client) updateAudioState() {
	if c.output != nil {
		c.output.SetSuspended(c.app.AppState() == core.AppSuspended)
	}
}

func (c *client) fail(err error) {
	if c.err == nil {
		c.err = err
	}
	c.app.RequestQuit()
}

func (c *client) tick(ctx *core.SystemCtx) {
	if c.loading != nil || c.err != nil || c.app.QuitRequested() {
		return
	}
	a := *ctx.MustResource[*core.ActionSnapshot]()
	m := ctx.MustResource[*core.ActionMap]()
	in := ctx.MustResource[*core.InputSnapshot]()
	c.prompts.Observe(in)
	lost := false
	for _, e := range in.Events() {
		if e.Kind == core.InputFocus && e.X == 0 {
			lost = true
		}
	}
	before := c.menu.Screen()
	if before != menu.Play {
		a = c.menuActions
	}
	if before == menu.Book && !lost {
		_, dy := in.Scroll()
		c.menu.ScrollBook(dy)
	}
	result := c.menu.Tick(a, m, &c.prefs, lost, c.click)
	if before == menu.Play && c.menu.Screen() == menu.Play && a.Pressed&m.Action("interact") != 0 && c.sim.AtBook() {
		result = c.menu.ReadBook()
	}
	if before == menu.Play && c.menu.Screen() == menu.Play && !lost {
		result = c.tenderDialogue()
	}
	c.updateMenuAudio(in.Focused(), before, result)
	c.changed = c.changed || result.Changed
	if result.Quit {
		c.app.RequestQuit()
		return
	}

	if before == menu.Main || result.Start || ((before == menu.Video || before == menu.Settings || before == menu.Audio) && !c.sim.Paused()) {
		return
	}
	f := session.Actions(m, a, c.prefs, lost)
	if before != menu.Play || result.Command == session.BeginDialogue {
		f = session.Frame{}
	}
	f.Tick = c.sim.Tick() + 1
	if result.Command != session.None {
		f.Command = result.Command
		f.Value = result.Value
	}
	c.previous = c.sim.Position()
	c.prevTender = c.sim.TenderPosition()
	if before == menu.Play && c.menu.Screen() == menu.Play && f.Command == session.None {
		f.Command = c.loader.take(c.sim)
	}
	line := c.sim.ActiveDialogue()
	prior := c.sim.Hall()
	if err := c.dev.step(c.sim, f); err != nil {
		c.fail(err)
		return
	}
	if before == menu.Dialogue && f.Command == session.Resume {
		c.continueSpeech(line)
	}
	if f.Command == session.FailSluice {
		c.menu.ShowLoadError()
	}
	if f.Command == session.ResetLevel {
		c.speech, c.caption, c.exit = hudCue{}, hudCue{}, hudExit{}
		c.previous = c.sim.Position()
		c.prevTender = c.sim.TenderPosition()
	} else if key := sound.Changes(prior, c.sim.Hall()).Caption(); key != "" {
		c.caption = hudCue{key, c.sim.SimulationTick()}
	}
	if c.sound != nil {
		c.sound.Update(c.sim, c.prefs)
		if c.output != nil {
			c.dev.playMusic(c.output.Mixer)
		}
	}
}

func (c *client) update(*core.SystemCtx) {
	if c.loading != nil {
		ready, err := c.loading.poll()
		if err != nil {
			c.fail(err)
			return
		}
		if ready && c.window.Stats().Images > 0 {
			if err := c.loading.close(); err != nil {
				c.fail(err)
				return
			}
			c.loading = nil
		}
	}
	c.loader.update(c.sim)
	c.room.Stream(c.view, c.sim, c.fail)
	c.window.SetPointerLocked(c.menu.Screen() == menu.Play && c.window.Focused())
	c.metrics.MeasureUI(c.prepareUI)
	if c.changed && c.menu.Screen() != menu.Audio {
		if err := c.prefs.Save(c.dir); err != nil {
			c.fail(err)
		}
		c.changed = false
	}
}

// uiScale returns the pixels of a point of the interface. A window has at least
// 1280 × 720 points, whatever its size and that of the display, so that text is
// as large on each. The player's choice makes it larger, which leaves fewer.
func (c *client) uiScale() float32 {
	w, h := c.window.FramebufferSize()
	return viewui.CanvasScale(w, h, float32(math.Inf(1)), 1) * max(c.prefs.UIScale, .5)
}

// sized is an interface that draws for the pixels of the window. Others have
// pictures of one size, which the canvas makes larger.
type sized interface {
	Resize(width, height int, scale float32)
	PictureScale() float32
}

// resizeUI follows the window and the player's choice.
func (c *client) resizeUI() {
	w, h := c.window.FramebufferSize()
	if w <= 0 || h <= 0 {
		return // it is minimized
	}
	for _, host := range []any{c.panel, c.hud} {
		if s, ok := host.(sized); ok {
			s.Resize(w, h, c.uiScale())
		}
	}
}

func (c *client) pictureScale(host any) float32 {
	if s, ok := host.(sized); ok {
		return s.PictureScale()
	}
	return c.uiScale()
}

func (c *client) hitPanel(canvas viewui.PanelCanvas, x, y float32) int {
	if c.screen.HasHUD() {
		return -1 // The previous menu can still have a cached image.
	}
	return c.panel.Hit(canvas.PanelPointAtScale(c.panel.Image(), x, y, c.pictureScale(c.panel)))
}

func (c *client) drawHUD(canvas viewui.HUDCanvas) {
	surface, fade := c.renderHUD()
	if err := canvas.SetSurfaceHUDFade(surface, c.pictureScale(c.hud), fade); err != nil {
		c.fail(err)
	}
}

func (c *client) drawUI(canvas viewui.PanelCanvas) {
	if c.screen.HasHUD() {
		return
	}
	c.panel.ShowPacket(&c.screen)
	err := canvas.DrawPanelAtScale(c.panel.Image(), c.pictureScale(c.panel))
	if err != nil {
		c.fail(err)
	}
}

func (c *client) prepareUI() {
	c.resizeUI()
	if c.loading != nil {
		if !c.screen.Pack(menu.Loading(c.locale, c.loading.progress)) {
			c.fail(fmt.Errorf("loading UI text exceeds frame arena"))
		}
		return
	}
	p := c.menu.Panel(c.locale, c.prefs)
	if c.menu.Screen() == menu.Main {
		p.Subtitle = c.buildLabel
	}
	if p.Count > 0 && c.window.Focused() {
		x, y := c.app.Input().Snapshot().Pointer()
		row := c.hitPanel(c.window, x, y)
		p.Hover(row)
	}
	if c.menu.Screen() == menu.Play {
		c.prepareHUD()
	} else if !c.screen.Pack(p) {
		c.fail(fmt.Errorf("game UI text exceeds frame arena"))
		return
	}
}

func (c *client) Shutdown(*core.App) error {
	c.room.Close()
	if c.loading != nil {
		return c.loading.close()
	}
	if c.changed {
		return c.prefs.Save(c.dir)
	}
	return nil
}

func (c *client) pose(ctx *core.SystemCtx, w *core.World, st world.Store) {
	if w.Name() != "view" {
		return
	}

	feet, eye, rot := c.camera(ctx.Time().Alpha)
	npc := c.prevTender.Add(c.sim.TenderPosition().Sub(c.prevTender).Mul(ctx.Time().Alpha))
	c.room.Pose(ctx, st, c.sim, feet, npc, eye, rot)
}

// camera consumes no input. Between fixed ticks it adds only motion
// still queued for simulation, using the interpolated Keeper position.
func (c *client) camera(alpha float32) (mgl32.Vec3, mgl32.Vec3, mgl32.Quat) {
	feet := c.previous.Add(c.sim.Position().Sub(c.previous).Mul(alpha))
	var dx, dy float32
	if c.menu.Screen() == menu.Play {
		dx, dy = c.app.Input().PendingMotion()
	}
	dx *= .0025 * c.prefs.Sensitivity
	dy *= .0025 * c.prefs.Sensitivity
	if c.prefs.InvertY {
		dy = -dy
	}
	eye, rot := c.sim.Camera(feet, dx, dy)
	if c.menu.Screen() == menu.Main || (c.menu.Screen() == menu.Video || c.menu.Screen() == menu.Settings || c.menu.Screen() == menu.Audio) && !c.sim.Paused() {
		eye = mgl32.Vec3{2.7, 1.85, 4.8}
		rot = mgl32.QuatRotate(.54, mgl32.Vec3{0, 1, 0}).Mul(mgl32.QuatRotate(-.1, mgl32.Vec3{1, 0, 0}))
	}
	return feet, eye, rot
}

func (c *client) loadHUD(m *core.ActionMap, w platform.Window) {
	var variants [core.DeviceGamepad + 1]map[string]string
	for device := range variants {
		p := input.Prompts{Device: core.InputDevice(device)}
		variants[device] = map[string]string{"key": p.Label(m, w, "interact"), "drop": p.Label(m, w, "drop")}
	}
	c.hud.Load(objectives, c.locale.Format, nil, variants[:]...)
}
