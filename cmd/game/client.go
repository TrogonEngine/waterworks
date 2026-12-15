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
	"github.com/trogonengine/core/script"
	diag "github.com/trogonengine/diagnostics"
	audio "github.com/trogonengine/mixer"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/scenerender"
	"github.com/trogonengine/render/window"
	"github.com/trogonengine/text"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"github.com/trogonengine/waterworks/game/components"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/save"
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
	"hud.depotSwitch", "hud.tendersAwake", "hud.crankTaken", "hud.waterRises", "hud.waterFull",
}

type client struct {
	autosave   *autosave
	saveNotice string
	audioMode  string
	loading    *startupLoad
	loader     roomLoader
	metrics    *diag.Plugin
	screen     viewui.Packet
	speech     hudCue
	caption    hudCue
	exit       hudExit
	view       *core.World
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
	saves        *saver

	saved    save.Loaded // what Continue loads
	inGame   bool        // the session holds a game the player started
	incoming *gameLoad
	swaps    *core.TaskGroup
	monitor  *script.Monitor
	latch    session.Latch
	slow     slowWatch
	saveErr  error // already shown

	shown            settings.Preferences // options the HUD and window title show
	retitle, relabel bool                 // but do not show yet; see redrawTexts
	appliedVideo     settings.Video       // the renderer has
	shownVideo       settings.Video       // the window has
	videoRenderer    *render.Renderer     // owns the cached video settings
	displayApplied   bool
	shownVSync       bool
	shownCap         int
	onBattery        bool
	scaleFlag        float32 // -resolution-scale wins over the setting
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
	if err := app.AddSystem(core.Update, core.System{Name: "client.menu", ReadsRes: core.Types(core.T[*core.ActionMap]()), WritesRes: core.Types(core.T[assets.Registry]()), Run: c.update}); err != nil {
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
			c.prefs.Preset = firstPreset(caps)
			c.changed = true
		}
		if caps.DeviceType == gfx.DeviceCPU && !c.dev.scripted() {
			c.menu.Warn("software", caps.Adapter)
		}
		c.findControls(r)
		if err := c.applyVideo(r); err != nil {
			return err
		}
		c.loading.keys = r.BuiltinKeys(dev.SurfaceFormat())
		c.loading.pipelines = r.Pipelines()
		c.loading.pipelines.Request(c.loading.keys...)
		// The menu waits for the current setting only. The others follow in
		// the background, so that the Video page never waits for a compile.
		// Scripted runs keep one setting.
		if all, ok := any(r).(interface{ PrewarmSettings(...gfx.TextureFormat) }); ok && !c.dev.scripted() {
			all.PrewarmSettings(dev.SurfaceFormat())
		}
	}
	c.loading.registry = app.MustResource[assets.Registry]()
	w, err := app.CreateWorld(core.WorldConfig{Name: "view", Mode: core.WorldEdit})
	if err != nil {
		return err
	}
	st, _ := world.StoreOf(w)
	win, _ := app.Resource[platform.Window]()
	c.menu.Label = func(b input.Button) string { return c.prompts.ButtonLabel(win, b) }
	actions := app.MustResource[*core.ActionMap]()
	if err := input.Apply(actions, c.prefs.Bindings, nil); err != nil {
		return err
	}
	c.shown, c.shownVSync = c.prefs, c.prefs.VSync
	c.loadHUD(actions, win)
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
		c.output.SetSuspended(c.app.AppState() == core.AppSuspended || hostSilent())
	}
}

func (c *client) fail(err error) {
	if c.err == nil {
		c.err = err
	}
	c.app.RequestQuit()
}

func (c *client) tick(ctx *core.SystemCtx) {
	if c.loading != nil || c.incoming != nil || c.err != nil || c.app.QuitRequested() {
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
	var result menu.Result
	if before == menu.Rebind {
		// The prompt takes any button, also those the menu would act on.
		result = c.menu.Capture(in, &c.prefs)
	} else {
		result = c.menu.Tick(a, m, &c.prefs, lost, c.click)
	}
	if before == menu.Play && c.menu.Screen() == menu.Play && a.Pressed&m.Action("interact") != 0 && c.sim.AtBook() {
		result = c.menu.ReadBook()
	}
	if before == menu.Play && c.menu.Screen() == menu.Play && !lost {
		result = c.tenderDialogue()
	}
	c.updateMenuAudio(in.Focused(), before, result)
	c.changed = c.changed || result.Changed
	if result.Changed || result.Rebound {
		if err := c.applyOptions(m, in, result.Rebound); err != nil {
			c.fail(err)
			return
		}
	}
	switch {
	case result.Quit:
		if result.Discard {
			c.inGame = false
		}
		c.app.RequestQuit()
		return
	case result.Start:
		if c.autosave != nil {
			c.autosave.current = session.Progress{}
		}
		c.start()
		return
	case result.Continue:
		if c.autosave != nil && !c.inGame {
			if err := c.startCampaign(); err != nil {
				c.fail(err)
				return
			}
			c.enter()
			return
		}
		c.resume()
		return
	case result.Save, result.ToMain:
		if c.saves != nil {
			c.saves.save()
		}
		if result.ToMain {
			if c.saves != nil {
				c.menu.Saved = menu.GoodSave
			}
			c.menu.ShowMain()
		}
	}
	if before == menu.Play {
		c.inGame = true
	}
	if c.atMain(before) {
		return
	}
	f := session.Actions(m, a, c.prefs, lost)
	if before != menu.Play || result.Command == session.BeginDialogue {
		f = session.Frame{}
	}
	f = c.confine(f)
	f.Tick = c.sim.Tick() + 1
	if result.Command != session.None {
		f.Command = result.Command
		f.Value = result.Value
	}
	c.previous = c.sim.Position()
	c.prevTender = c.sim.TenderPosition()
	if before == menu.Play && c.menu.Screen() == menu.Play && f.Command == session.None {
		if c.sim.Paused() && !c.sim.RoomFailed() {
			f.Command = session.Resume // a save made in the pause menu
		} else {
			f.Command = c.loader.take(c.sim)
		}
	}
	c.latch.Apply(&f, c.prefs.Access, c.sim.AtSwitch())
	line := c.sim.ActiveDialogue()
	prior := c.sim.Hall()
	if err := c.dev.step(c.sim, f); err != nil {
		c.fail(err)
		return
	}
	if c.saves != nil {
		if err := c.saves.recorded(f); err != nil {
			c.fail(err)
			return
		}
		if f.Command == session.ActivateSluice {
			c.saves.save() // the autosave at a room checkpoint
		}
	}
	if f.Command != session.ResetLevel {
		c.saveChanges()
	}
	if before == menu.Dialogue && f.Command == session.Resume {
		c.continueSpeech(line)
	}
	if f.Command == session.FailSluice {
		c.menu.ShowLoadError()
	}
	if f.Command == session.ResetLevel {
		c.speech, c.caption, c.exit = hudCue{}, hudCue{}, hudExit{}
		c.inGame = false // the reset session is a new game
		c.refreshSaves()
		if c.autosave != nil {
			c.menu.ShowMain()
		}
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
	c.pollAutosave()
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
	c.redrawTexts()
	c.pollLoad()
	if c.incoming == nil {
		c.loader.update(c.sim)
		c.room.Stream(c.view, c.sim, c.fail)
	}
	c.applyDisplay()
	c.warnSaveError()
	if c.slow.observe(c.app.Time().Delta, c.app.Clock().Dropped(), c.menu.Screen() == menu.Play && c.loading == nil && c.incoming == nil) && !c.dev.scripted() {
		c.menu.Warn("slow", "")
	}
	c.window.SetPointerLocked(c.menu.Screen() == menu.Play && c.window.Focused())
	c.metrics.MeasureUI(c.prepareUI)
	if c.changed && c.menu.Screen() != menu.Audio && !c.menu.Unconfirmed() {
		if err := c.savePrefs(); err != nil {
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
	if l := c.incoming; l != nil {
		if !c.screen.Pack(menu.Loading(c.locale, math.Float32frombits(l.progress.Load()))) {
			c.fail(fmt.Errorf("loading UI text exceeds frame arena"))
		}
		return
	}
	p := c.menu.Panel(c.locale, c.prefs)
	if c.menu.Screen() == menu.Main {
		p.Subtitle = c.buildLabel
	}
	if c.saveNotice != "" && (c.menu.Screen() == menu.Main || c.menu.Screen() == menu.Paused) {
		p.Subtitle = c.locale.Format(c.saveNotice, 0, nil)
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
	if c.swaps != nil {
		_ = c.swaps.Shutdown(shutdownSaveWait)
	}
	c.finishSaves()
	c.menu.Discard(&c.prefs)
	c.room.Close()
	if c.loading != nil {
		return c.loading.close()
	}
	if c.changed {
		return c.savePrefs()
	}
	return nil
}

// finishSaves saves a game in progress when the game quits, its window
// closes or it receives SIGTERM, and waits up to shutdownSaveWait for the
// pending writes (§15.6).
func (c *client) finishSaves() {
	if c.saves == nil {
		return
	}
	if c.inGame {
		c.saves.save()
	}
	if !c.saves.wait(shutdownSaveWait) {
		c.saves.log.Warn("quit before a save finished; the previous save is kept")
	}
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
	if c.menu.Screen() == menu.Play {
		x, y := input.StickLook(c.app.Input().Snapshot())
		dx += x * alpha
		dy += y * alpha
	}
	dx *= .0025 * c.prefs.Sensitivity
	dy *= .0025 * c.prefs.Sensitivity
	if c.prefs.InvertY {
		dy = -dy
	}
	eye, rot := c.sim.Camera(feet, dx, dy)
	if c.atMain(c.menu.Screen()) {
		eye = mgl32.Vec3{2.7, 1.85, 4.8}
		rot = mgl32.QuatRotate(.54, mgl32.Vec3{0, 1, 0}).Mul(mgl32.QuatRotate(-.1, mgl32.Vec3{1, 0, 0}))
	}
	return feet, eye, rot
}

// warnSaveError shows each failed save once.
func (c *client) warnSaveError() {
	if c.saves == nil {
		return
	}
	if err := c.saves.Err(); err != nil && err != c.saveErr {
		c.saveErr = err
		c.menu.Warn("save", "")
	}
}

// atMain reports the main menu or a page opened from it. The session does
// not step there.
func (c *client) atMain(screen menu.Screen) bool {
	return screen == menu.Main || !c.inGame && screen != menu.Play && screen != menu.LoadError || c.incoming != nil
}

func (c *client) loadHUD(m *core.ActionMap, w platform.Window) {
	var variants [core.DeviceGamepad + 1]map[string]string
	for device := range variants {
		p := input.Prompts{Device: core.InputDevice(device), PadLabel: c.prompts.PadLabel}
		variants[device] = map[string]string{"key": p.Label(m, w, "interact"), "drop": p.Label(m, w, "drop")}
	}
	c.hud.Load(objectives, c.locale.Format, nil, variants[:]...)
	if h, ok := c.hud.(*gameHUD); ok {
		h.style(c.prefs.Access, c.locale.Format)
	}
}
