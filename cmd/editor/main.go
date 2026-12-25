// Command editor opens a Waterworks scene and its live greybox preview.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/script"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/trogon/editor/document"
	widgets "github.com/trogonengine/trogon/editor/ui"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/scenerender"
	"github.com/trogonengine/trogon/render/wgpu"
	"github.com/trogonengine/trogon/render/window"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/cmd/internal/windowcfg"
	gamecomponents "github.com/trogonengine/waterworks/game/components"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
)

func init() { runtime.LockOSThread() }
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "editor:", err)
		os.Exit(1)
	}
}

func run() error {
	aa := windowcfg.AntiAliasing(flag.CommandLine, "auto")
	synced := flag.Bool("journal-synced", false, "sync every edit to disk before returning (default group commit every 100 ms)")
	root := flag.String("project", ".", "project directory")
	file := flag.String("scene", "game/rooms/waterworks.scene", "project-relative scene or prefab")
	from := flag.String("recover-from", "", "old project-relative scene name for an orphaned journal")
	safe := flag.Bool("recover-safe", false, "restore up to the interrupted record and archive the full journal")
	recoverEdits := flag.Bool("recover", false, "replay the unsaved journal for this scene")
	restore := flag.Bool("restore-session", false, "reopen linked rooms, camera, selection and unsaved journals")
	debugLevers := flag.Bool("debug-levers", false, "PIE only: enable the panic and watchdog levers in the map room")
	manual := flag.Bool("manual", false, "start with the hierarchy and manual tools")
	labNow := flag.Bool("playtests", false, "open the playtest lab at startup")
	playNow := flag.Bool("play", false, "start in Play mode using the open level")
	duration := flag.Duration("duration", 0, "close after this duration for smoke tests")
	src := flag.String("import-asset", "", "import a source file and exit")
	assetFrom := flag.String("move-asset", "", "move an indexed path relative to assets/ and exit")
	to := flag.String("asset-to", "", "destination in an existing folder under assets/")
	noVSync := flag.Bool("no-vsync", false, "disable vertical sync for editor measurements")
	replay := addReplayFlags(flag.CommandLine)
	addAgentFlags(flag.CommandLine)
	flag.Parse()
	if handled, err := serveAgentFarm(*root, *file); handled {
		return err
	}
	if *src != "" || *assetFrom != "" || *to != "" {
		item, err := assetCommand(context.Background(), *root, *src, *assetFrom, *to)
		if err != nil {
			return err
		}
		fmt.Println(item.ID, item.Path)
		return nil
	}
	if handled, err := replay(); handled {
		return err
	}
	log := slog.New(core.NewRedactHandler(slog.NewTextHandler(os.Stderr, nil)))
	e := &editor{antiAliasing: *aa, synced: *synced, noVSync: *noVSync, restoreSession: *restore, debugLevers: *debugLevers, root: *root, file: *file, playNow: *playNow, labNow: *labNow, missionNow: !*manual, recovery: document.Recovery{From: *from, Replay: *recoverEdits || *restore, Safe: *safe}, distance: 13, mode: translate, angle: .43}
	app, err := e.newApp(log)
	if err != nil {
		return err
	}
	if *duration > 0 {
		timer := time.AfterFunc(*duration, app.RequestQuit)
		defer timer.Stop()
	}
	return errors.Join(e.win.Drive(context.Background(), app), e.err)
}

func (e *editor) needsDraw() bool {
	return e.uploadDirty || e.drag != nil || e.pendingPick != nil || e.layer == nil || e.buildingHierarchy() || e.drawnFirst != e.first() || e.play != nil || e.doc != nil && e.drawnRevision != e.doc.Revision()
}

func (e *editor) newApp(log *slog.Logger) (*core.App, error) {
	if err := windowcfg.Prepare(); err != nil {
		return nil, err
	}
	e.win = window.New(window.Config{TextInput: true, NoVSync: e.noVSync, Title: "Trogon Studio   /   Waterworks   /   " + filepath.Base(e.file), Width: 1440, Height: 900, Logger: log, NeedsDraw: e.needsDraw})
	e.textInput = e.win
	src := assets.NewMemSource()
	e.meshes = &meshLibrary{root: e.root, source: src}
	for _, mesh := range testscene.WaterworksAssets() {
		if err := src.Put(mesh); err != nil {
			return nil, err
		}
	}
	renderer := scenerender.New(scenerender.Config{
		Surface: true, Panel: e.surfacePanel, World: "viewport", Log: log,
		OnPendingChanged: func() { e.uploadDirty = true },
	})
	e.setView = renderer.SetWorld
	agents, err := e.agentPlugins(log)
	if err != nil {
		return nil, err
	}
	aa := e.antiAliasing
	if aa == "" {
		aa = render.AAAuto
	}
	app := core.NewApp(append([]core.Plugin{e.diagnostics(), e.win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{Logger: log, AntiAliasing: aa}), store.New(), assets.NewPlugin(assets.Config{Source: e.meshes, Log: log}), renderer, e}, agents...)...)
	if err := trogon.ParallelSystems(app, 0); err != nil {
		return nil, err
	}
	if err := input.Install(app); err != nil {
		return nil, err
	}
	if err := e.startInputLog(app); err != nil {
		return nil, err
	}
	return app, nil
}

type press struct {
	event       core.InputEvent
	ctrl, shift bool
	x, y        float32
}

type editor struct {
	antiAliasing          render.AntiAliasing
	textShaper            editorShaper
	missionNow, useClaude bool
	lab                   *playtestLab
	labJobs               *core.TaskGroup
	// labCaptures keeps each route's last passing run on the open level
	// while the editor runs, so a later failure can find its first
	// changed tick after the lab is closed and reopened.
	labCaptures           map[string]*playtest.Trace
	labNow                bool
	rowDrag               *hierarchyDrag
	filter                string
	filterFocus           bool
	filterRows            filterCache
	cycle                 pickCycle
	pendingPick           *pixelPick
	reports               []ui.RecoveryPanel
	conflict              *conflictView
	checkout              *checkoutView
	noVSync               bool
	browser               assetPanel
	meshes                *meshLibrary
	drawnRevision         uint64
	refreshed             uint64 // the document revision the proxies show
	agents                agentView
	uploadDirty           bool
	beforeBottle          float32
	drawnFirst            int
	drawnUI               ui.Editor
	painter               widgets.EditorPainter
	materials             map[uuid.UUID][4]float32
	mat                   *materialEdit
	number                *numberEdit
	fields                *schemaPanel
	inspectorFirst        int
	dock                  ui.Dock
	split                 dockDrag
	clipboard             document.Clipboard
	componentClip         document.ComponentClipboard
	scroll, anchor        int
	extra                 map[uuid.UUID]bool
	restoreSession, ready bool
	checkpoints           workspaceCheckpoint
	debugLevers           bool
	monitor               script.Monitor
	stockCache            rooms.LayoutCache
	level                 string
	opened                map[string]*document.Document
	focus                 vec
	journals              *core.TaskGroup
	synced                bool
	journalNotice         string
	menu                  menuState
	setView               func(string)
	playNow               bool
	ctrl, shift           bool
	play                  *play
	pending               []session.Frame
	mode                  tool
	local                 bool
	drag                  *drag
	presses               []press
	core.BasePlugin
	app                   *core.App // set by Build
	root, file            string
	recovery              document.Recovery
	win                   *window.Plugin
	textInput             platform.TextInput // the window's input method, nil in tests
	ime                   editorIME
	recordInput           func(core.InputEvent) // dev input recording (inputlog_dev.go)
	probeInput            func(core.InputEvent) // dev field probes (inputlog_dev.go)
	doc                   *document.Document
	view                  *core.World
	camera                world.Entity
	rows                  []entry
	hierarchy             []roomRows
	selected, axis        int
	angle, distance, tilt float32
	navigation            *cameraDrag
	box                   *selectionBox
	layer                 *image.RGBA
	width, height         int
	status                string
	err                   error
}

type entry struct {
	labelParents        [2]uuid.UUID
	hidden              bool
	imported            bool
	center, half        vec
	shape               uuid.UUID
	id                  uuid.UUID
	name                string
	proxy               world.Entity
	mesh, bottle, light bool
}

func (*editor) ID() string { return "editor" }
func (*editor) Requires() []core.Capability {
	return []core.Capability{platform.CapWindow, gfx.CapRenderer, world.Capability}
}

// OptionalAfter builds the editor after physics, when an agent build
// composes it (agent_host.go): physics then registers the collider.
func (*editor) OptionalAfter() []core.Capability { return []core.Capability{physics.Capability} }

func (e *editor) Build(a *core.App) error {
	e.app = a
	if !agentPhysics {
		if err := world.Register(a, world.Define[physics.Collider](physics.DefaultCollider())); err != nil {
			return err
		}
	}
	if err := gamecomponents.Register(a); err != nil {
		return err
	}
	if err := roomview.InstallPresentation(a, func() (*roomview.View, *session.Session) {
		if e.play != nil && e.play.failure == nil {
			return &e.play.room, e.play.sim
		}
		return nil, nil
	}, func(err error) { e.play.failure = err; e.play.paused = true }); err != nil {
		return err
	}
	if err := e.installGrid(a); err != nil {
		return err
	}
	if err := a.MustResource[world.Systems]().AddSystem(core.PostUpdate, world.System{
		Decl: core.System{Name: "editor.play.camera", Before: []string{"world.propagate_edit", scenerender.SystemExtract}, Writes: core.Types(core.T[world.Transform](), core.T[gfx.SceneLight](), core.T[gfx.MeshInstance]())}, Derived: true, Run: e.posePlay,
	}); err != nil {
		return err
	}
	if err := a.AddSystem(core.FixedUpdate, core.System{Name: "editor.input", After: []string{input.SystemName}, ReadsRes: core.Types(core.T[*core.InputSnapshot](), core.T[*core.ActionMap](), core.T[*core.ActionSnapshot]()), Run: func(ctx *core.SystemCtx) {
		in := ctx.MustResource[*core.InputSnapshot]()
		if e.navigation != nil {
			e.navigation.sample(in, float32(ctx.Time().TickSeconds()))
		}

		if p := e.play; p != nil && !p.paused && e.menu.group == "" {
			f := session.Frame{}
			if !p.ejected {
				f = session.Actions(ctx.MustResource[*core.ActionMap](), *ctx.MustResource[*core.ActionSnapshot](), p.prefs, false)
				if f.Command == session.Pause || f.Command == session.Resume {
					f.Command = session.None
				}
			}
			e.pending = append(e.pending, f)
		}
		for _, event := range in.Events() {
			if e.recordInput != nil {
				e.recordInput(event)
			}
			if event.Kind == core.InputReset || event.Kind == core.InputFocus && event.X == 0 {
				e.ctrl, e.shift = false, false
			}
			if event.Device == core.DeviceKeyboard && (event.Kind == core.InputPress || event.Kind == core.InputRelease) {
				switch event.Code {
				case platform.KeyLeftControl, platform.KeyRightControl:
					e.ctrl = event.Kind == core.InputPress
				case platform.KeyLeftShift, platform.KeyRightShift:
					e.shift = event.Kind == core.InputPress
				}
			}
			if event.Kind != core.InputText && event.Kind != core.InputCompose && event.Kind != core.InputPress && event.Kind != core.InputFocus && event.Kind != core.InputReset && !(event.Device == core.DeviceMouse && (event.Kind == core.InputRelease || event.Kind == core.InputPointer || event.Kind == core.InputScroll)) {
				continue
			}
			x, y := in.Pointer()
			if event.Kind == core.InputPointer {
				x, y = event.X, event.Y
			}
			e.presses = append(e.presses, press{event, e.ctrl, e.shift, x, y})
		}
	}}); err != nil {
		return err
	}
	if err := a.AddSystem(core.Update, core.System{Name: "editor.dispatch", Run: func(*core.SystemCtx) {
		e.indexRooms()
		if err := e.checkpointWorkspace(time.Now()); err != nil {
			e.status = "Session checkpoint failed    /    " + err.Error()
			e.layer = nil
		}
		e.pollAssets()
		e.pollAgents(time.Now())
		if e.lab != nil && (len(e.lab.done) > 0 || len(e.lab.progress) > 0) {
			if err := a.Post(e.pollLab); err != nil {
				e.lab.notice = err.Error()
				e.layer = nil
			}
		}
		e.moveCamera()
		e.drivePlay()
		if notice := e.journalStatus(); notice != e.journalNotice {
			e.journalNotice = notice
			e.layer = nil
		}
		for _, input := range e.presses {
			if err := a.Post(func() { e.dispatchPress(input) }); err != nil {
				e.status = err.Error()
				e.layer = nil
			}
		}
		e.presses = e.presses[:0]
	}}); err != nil {
		return err
	}
	return a.AddSystem(core.Render, core.System{Name: "editor.overlay", After: []string{render.SystemDraw},
		ReadsRes: core.Types(core.T[*gfx.Packets]()), WritesRes: core.Types(core.T[gfx.Renderer]()),
		Run: func(ctx *core.SystemCtx) {
			if e.pendingPick != nil {
				e.readPick(a, ctx)
			}
			w, h := e.win.FramebufferSize()
			if w < 1 || h < 1 {
				return
			}
			layer, _ := viewportLayout(e.dock, w, h, e.win.ScaleFactor())
			e.uploadDirty = false
			dirty := e.paintOverlay(layer.X, layer.Y)
			// A scale transition can move the IME candidate rectangle even
			// when the layer and caret stay fixed and no input arrives.
			if e.ime.on && e.ime.framebuffer != image.Pt(w, h) {
				e.syncTextInput()
			}
			if err := e.win.DrawOverlayRegion(e.layer, dirty); err != nil {
				e.err = err
				a.RequestQuit()
			}
		}})
}

func (e *editor) Init(a *core.App) error {
	if dev, ok := a.MustResource[gfx.Device]().(gfx.SurfaceDevice); ok {
		if r, ok := a.MustResource[gfx.Renderer]().(*render.Renderer); ok {
			if err := r.PrewarmBuiltins(dev.SurfaceFormat()); err != nil {
				return err
			}
		}
	}
	d, err := e.openInitial(a)
	if errors.Is(err, document.ErrRecovery) {
		return fmt.Errorf("%w: run with -recover to replay edits", err)
	}
	if err != nil {
		return err
	}
	if !e.synced {
		e.journals, err = a.NewTaskGroup("editor.journals", nil)
		if err != nil {
			return err
		}
		if err = d.StartJournalWriter(e.journals); err != nil {
			return err
		}
	}
	e.doc = d
	e.view, err = a.CreateWorld(core.WorldConfig{Name: "viewport", Mode: core.WorldEdit})
	if err != nil {
		return err
	}
	if err := e.buildPreview(); err != nil {
		return err
	}
	e.frameBottle()
	e.loadMaterials()
	e.status = fmt.Sprintf("Opened %s    /    %d entities    /    Greybox preview", e.file, len(e.rows))
	e.showRecovery(e.file, d)
	e.refresh()
	if e.restoreSession {
		if err := e.restoreWorkspace(); err != nil {
			return err
		}
	}
	if err := e.watchScenes(a); err != nil {
		return err
	}
	if err := e.openAgentRooms(); err != nil {
		return err
	}
	e.ready = true
	if e.playNow {
		return e.startPlay()
	}
	if e.labNow && len(e.reports) == 0 {
		e.openLab()
	} else if e.missionNow && len(e.reports) == 0 {
		e.openMission(false)
	}
	return nil
}

func (e *editor) showRecovery(file string, d *document.Document) {
	if d.PendingMerge() {
		e.status = "Recovered against prior scene    /    Ctrl+S to merge disk changes"
	}
	r := d.RecoveryNotice()
	if r.Record == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, d.RecoveryReport())
	e.reports = append(e.reports, ui.RecoveryPanel{Document: filepath.Base(file), Reason: r.Reason, Record: r.Record, Archive: r.Archive})
	e.layer = nil
}

func (e *editor) position() mgl32.Vec3 {
	s, _ := world.StoreOf(e.doc.World())
	obj, _ := s.Lookup(e.rows[e.selected].id)
	return s.Get(obj, world.TransformComponentID).(*world.Transform).Position
}

func (e *editor) packet() ui.Editor {
	mode := e.mode.String() + "   /   World"
	if e.local || e.mode == scale {
		mode = e.mode.String() + "   /   Local"
	}
	if e.play != nil {
		mode = "PLAY    /    F8 eject    F6 pause"
	}
	p := ui.Editor{Shaper: &e.textShaper, Halos: e.halos(), Agents: e.agents.bar, Markers: e.markers(), Dock: e.dock, Empty: len(e.rows) == 0, Menu: e.menuPacket(), Tool: mode, Orientation: e.orientation(), Width: e.width, Height: e.height, Document: filepath.Base(e.file), Dirty: e.doc.Dirty(), Revision: e.doc.Revision(), Playing: e.play != nil, ToolIndex: int(e.mode), LevelView: len(e.hierarchy) > 0, RowCount: e.rowCount(), Status: e.status, Selected: e.primaryRow() - e.first(), Axis: e.axis, Filter: e.ime.filterPreedit(e.filter, e.filterFocus), FilterFocus: e.filterFocus}
	if len(e.reports) > 0 {
		p.Recovery = &e.reports[0]
	} else if e.checkout != nil {
		p.Checkout = e.checkout.packet()
	} else if e.conflict != nil {
		p.Conflict = e.conflict.packet()
	}
	if e.box != nil {
		p.Marquee = e.box.bounds
	}
	if p.Empty {
		p.Selected = -1
	} else {
		row := e.rows[e.selected]
		p.Name, p.ID, p.ActiveIcon = row.name, row.id.String()[:13], row.icon()
		p.SelectionCount = 1 + len(e.extra)
		p.Handles = e.axes()
		e.inspectorValues(&p)
	}
	if e.lab != nil {
		p.Lab = e.labPacket()
		if e.lab.preview {
			p.Handles = [3]ui.Handle{}
		}
	}
	if e.fields != nil {
		p.Fields = e.fields.packet(e.width, e.height)
		e.ime.fieldPreedit(p.Fields)
	}
	if e.browser.open {
		p.Browsing = true
		p.Assets = e.browser.page.cards
		p.AssetStatus = e.browser.page.status
		p.MoreAssets = e.browser.page.next > 0
	}
	if e.mat != nil {
		p.Material = e.mat.packet()
	}
	if notice := e.journalStatus(); notice != "" {
		p.Status = notice
	}
	first := e.first()
	n := min(e.pageSize(), p.RowCount-first)
	p.Rows = make([]string, n)
	p.Icons = make([]ui.EntityIcon, n)
	p.Hidden = make([]bool, n)
	p.Marked = make([]bool, n)
	e.fillRows(&p, first, 0, n)
	return p
}

func (e *editor) fillRows(p *ui.Editor, first, start, end int) {
	for i := start; i < end; i++ {
		file, j, r := e.rowAt(first + i)
		name := r.name
		if len(e.hierarchy) > 0 {
			name = strings.TrimSuffix(filepath.Base(file), ".scene") + " / " + name
		}
		if r.hidden {
			name = "[H] " + name
		}
		p.Rows[i], p.Icons[i] = name, r.icon()
		p.Hidden[i], p.Marked[i] = r.hidden, file == e.file && e.marked(j)
	}
}

// The painter shifts the retained pixels. Move the matching row data with
// them and format only the exposed strip. The rest of the packet still
// describes the retained layer, including panels that block scrolling.
func (e *editor) scrollOverlay(first int) image.Rectangle {
	p := &e.drawnUI
	n, delta := len(p.Rows), first-e.drawnFirst
	if delta <= -n || delta >= n || p.RowCount != e.rowCount() {
		return image.Rectangle{}
	}
	from, to := max(0, delta), max(0, -delta)
	copy(p.Rows[to:], p.Rows[from:])
	copy(p.Icons[to:], p.Icons[from:])
	copy(p.Hidden[to:], p.Hidden[from:])
	copy(p.Marked[to:], p.Marked[from:])
	if !p.Empty {
		p.Selected = e.primaryRow() - first
	}
	if delta > 0 {
		e.fillRows(p, first, n-delta, n)
	} else {
		e.fillRows(p, first, 0, -delta)
	}
	return e.painter.ScrollHierarchy(e.layer, *p, delta)
}

func (e *editor) handle(ev core.InputEvent, ctrl bool, x, y float32) {
	e.handlePress(press{ev, ctrl, e.shift, x, y})
}

// dispatchPress routes one input on the main thread: keyboard presses to
// shortcuts, the rest to handlePress. The input method follows the focused
// text field after every input.
func (e *editor) dispatchPress(input press) {
	e.ime.endGroup(input.event)
	defer e.syncTextInput()
	if e.probeInput != nil {
		defer e.probeInput(input.event)
	}
	if input.event.Kind == core.InputPress && input.event.Device == core.DeviceKeyboard && e.drag == nil && e.browser.drag == nil {
		// Candidate navigation and acceptance belong to the input method.
		// Escape keeps its existing field-cancel behaviour.
		if e.ime.comp.Active && input.event.Code != platform.KeyEscape {
			return
		}
		e.shortcut(chord{input.event.Code, input.ctrl, input.shift})
		return
	}
	e.handlePress(input)
}

func (e *editor) handlePress(input press) {
	if e.agentInput(input) {
		return
	}
	if e.lab != nil && !e.viewportGesture() {
		e.labInput(input)
		return
	}
	e.editorInput(input)
}

// Captured gestures retain pointer and cancellation events even outside the
// viewport. The agent workspace and the hierarchy share the same hit tests.
func (e *editor) viewportGesture() bool {
	return e.drag != nil || e.box != nil || e.navigation != nil
}

func (e *editor) editorInput(input press) {
	ev, ctrl, x, y := input.event, input.ctrl, input.x, input.y
	if ev.Kind == core.InputCompose {
		e.composeInput(ev)
		return
	}
	if ev.Kind == core.InputText {
		if e.filterFocus && !ctrl && e.fields == nil && e.checkout == nil && e.conflict == nil && len(e.reports) == 0 {
			e.filterText(rune(ev.X))
			return
		}
		if e.fields != nil && !ctrl && e.checkout == nil && e.conflict == nil && len(e.reports) == 0 {
			e.fieldText(rune(ev.X))
		}
		return
	}
	if ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0 || ev.Kind == core.InputPress {
		e.rowDrag = nil
	}
	if e.filterFocus && (ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0 || ev.Kind == core.InputPress && ev.Device == core.DeviceMouse) {
		e.filterFocus = false // a click on the field focuses it again
		e.layer = nil
	}
	if (len(e.reports) > 0 || e.conflict != nil || e.checkout != nil) && ev.Device == core.DeviceMouse && ev.Kind != core.InputReset && ev.Kind != core.InputFocus {
		return
	}
	if e.browser.drag != nil {
		if ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0 || ev.Device == core.DeviceKeyboard && ev.Code == platform.KeyEscape {
			e.browser.drag = nil
			e.layer = nil
		} else if ev.Kind == core.InputRelease && ev.Device == core.DeviceMouse && ev.Code == 0 {
			if e.win != nil {
				w, h := e.win.FramebufferSize()
				if w <= 0 || h <= 0 {
					e.browser.drag = nil
					return
				}
				x *= float32(e.width) / float32(w)
				y *= float32(e.height) / float32(h)
			}
			e.finishDrop(x, y)
			return
		} else {
			return
		}
		if ev.Device == core.DeviceKeyboard {
			return
		}
	}
	if ev.Kind == core.InputReset {
		if e.drag != nil {
			e.endDrag(x, y, ctrl, true)
		}
		e.fields = nil
		e.endCamera()
		e.box = nil
		e.layer = nil
		return
	}
	if ev.Kind == core.InputFocus {
		if ev.X == 0 {
			e.endCamera()
			e.box = nil
			e.layer = nil
			e.cancelDock()
			if e.mat != nil {
				e.mat.slider = -1
				e.mat.typing = false
				e.mat.show(e, nil)
			}
			e.cancelNumber()
			e.fields = nil
			e.menu = menuState{}
			e.layer = nil
		}
		if e.play != nil && ev.X == 0 {
			e.play.paused = true
			e.status = "Paused on focus loss    /    F6 to resume"
			e.layer = nil
		}
		if e.drag != nil && ev.X == 0 {
			e.endDrag(x, y, ctrl, true)
		}
		return
	}
	if ev.Device == core.DeviceKeyboard && e.drag == nil {
		e.shortcut(chord{ev.Code, ctrl, input.shift})
		return
	}
	if e.play != nil && !e.play.ejected && !e.play.paused && e.menu.group == "" {
		return
	}
	if e.drag != nil && ev.Device == core.DeviceKeyboard {
		if ev.Code == platform.KeyEscape {
			e.endDrag(x, y, ctrl, true)
		}
		return
	}
	if e.fields != nil {
		e.fieldPointer(ev, x, y)
		return
	}
	if e.mat != nil {
		if ev.Device == core.DeviceMouse && ev.Code == 0 && (ev.Kind == core.InputPress || ev.Kind == core.InputPointer || ev.Kind == core.InputRelease) {
			if e.win != nil {
				w, h := e.win.FramebufferSize()
				if w <= 0 || h <= 0 {
					return
				}
				x *= float32(e.width) / float32(w)
				y *= float32(e.height) / float32(h)
			}
			e.materialPointer(ev.Kind, int(x), int(y))
		}
		return
	}
	if e.box != nil && ev.Kind == core.InputScroll {
		return
	}
	if ev.Device == core.DeviceMouse && e.cameraButton(ev, x, y) {
		return
	}
	l, r, b := e.dock.Sizes(e.width, e.height)
	if ev.Device == core.DeviceMouse && ev.Kind == core.InputScroll && e.drag == nil {
		if e.win != nil {
			if w, _ := e.win.FramebufferSize(); w > 0 {
				x *= float32(e.width) / float32(w)
			}
		}
		delta := int(ev.Y * 3)
		if delta == 0 && ev.Y != 0 {
			delta = 1
			if ev.Y < 0 {
				delta = -1
			}
		}
		if x >= float32(e.width-r) {
			if e.number == nil && e.menu.group == "" && len(e.rows) > 0 {
				p := ui.Editor{Width: e.width, Height: e.height, Dock: e.dock}
				e.lightValues(&p)
				e.inspectorFirst = min(p.InspectorLimit(), max(0, p.InspectorFirst+delta))
				e.layer = nil
			}
			return
		}
		if x < float32(l) {
			e.scroll = e.first() + delta
			e.scroll = e.first()
			return
		}
		e.distance = min(45, max(2, e.distance+ev.Y))
		e.refresh()
		return
	}
	if ev.Device == core.DeviceMouse && ev.Code == 0 {
		if e.rowDrag == nil && e.box == nil && e.drag == nil && e.split.part == 0 && (e.number == nil || !e.number.pressed) && ev.Kind != core.InputPress {
			return
		}
		w, h := e.width, e.height
		if e.win != nil {
			w, h = e.win.FramebufferSize()
		}
		if w <= 0 || h <= 0 {
			return
		}
		x *= float32(e.width) / float32(w)
		y *= float32(e.height) / float32(h)
		if e.rowDrag != nil {
			e.dragHierarchy(ev.Kind, x, y)
			return
		}
		if e.box != nil {
			e.boxPointer(ev.Kind, int(x), int(y))
			return
		}
		if e.drag != nil {
			if ev.Kind == core.InputRelease {
				e.endDrag(x, y, ctrl, false)
			} else if ev.Kind == core.InputPointer {
				if _, err := e.previewDrag(x, y, ctrl); err != nil {
					e.status = err.Error()
					e.endDrag(x, y, ctrl, true)
				}
			}
			return
		}
		if ev.Kind == core.InputPress && e.number != nil {
			e.cancelNumber()
		}
		if e.clickMenu(int(x), int(y)) || e.chromeClick(ev.Kind, int(x), int(y)) || e.play != nil && !e.play.ejected || e.lab == nil && e.dockInput(ev.Kind, int(x), int(y)) || e.numberPointer(ev.Kind, x, y) || e.beginDrag(x, y) {
			return
		}
		if x < float32(l) && y >= ui.HierarchyFirst && y < float32(e.height-b) {
			i := e.first() + int(y-ui.HierarchyFirst)/ui.EditorRow
			if i < e.rowCount() {
				if err := e.selectHierarchy(i, ctrl, input.shift); err != nil {
					e.status = err.Error()
					e.layer = nil
					return
				}
				if !ctrl && !input.shift && e.play == nil && len(e.rows) > 0 {
					e.rowDrag = &hierarchyDrag{source: e.rows[e.selected].id, revision: e.doc.Revision(), start: y}
				}
			}
		} else if x > float32(l) && x < float32(e.width-r) && y > ui.ViewTop && y < float32(e.height-b) {
			if len(e.rows) == 0 && e.play == nil {
				return
			}
			if input.shift && e.mode == selectTool && e.play == nil {
				e.box = &selectionBox{start: image.Pt(int(x), int(y)), add: ctrl}
				return
			}
			if e.win != nil {
				e.queuePick(x, y, ctrl, input.shift)
				return
			}
			old := e.selected
			if e.pick(x, y) {
				i := e.selected
				e.selected = old
				e.selectRow(i, ctrl, input.shift)
			}
		} else {
			return
		}
	} else {
		return
	}
	if len(e.rows) == 0 {
		return
	}
	e.status = "Selected    /    " + e.rows[e.selected].name
	e.refresh()
}

func (e *editor) paintOverlay(w, h int) image.Rectangle {
	if e.layer != nil && e.width == w && e.height == h && e.drawnRevision == e.doc.Revision() {
		first := e.first()
		if first == e.drawnFirst {
			return image.Rectangle{}
		}
		if dirty := e.scrollOverlay(first); !dirty.Empty() {
			e.drawnFirst = first
			return dirty
		}
	}
	e.drawnRevision = e.doc.Revision()
	e.width, e.height = w, h
	e.drawnFirst = e.first()
	e.drawnUI = e.packet()
	e.layer = e.painter.Overlay(e.drawnUI)
	return image.Rectangle{}
}

func (e *editor) journalStatus() string {
	if e.mat != nil && !e.mat.pending {
		if s := journalNotice(e.mat.doc.Session()); s != "" {
			return "Material    /    " + s
		}
	}
	return journalNotice(e.doc)
}

func journalNotice(doc *document.Document) string {
	records, delayed, err := doc.JournalStatus()
	if err != nil {
		return fmt.Sprintf("JOURNAL WRITE FAILED    /    %d edits in memory    /    Retrying    /    %v", doc.PendingJournal(), err)
	}
	if delayed {
		return fmt.Sprintf("Journal synced through record %d    /    %d pending", records, doc.PendingJournal())
	}
	return ""
}
