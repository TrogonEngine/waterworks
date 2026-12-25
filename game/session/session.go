//god3:sim

// Package session drives the same fixed-tick Waterworks simulation from
// windowed input, a scenario runner or a recorded action stream.
package session

import (
	"fmt"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/script"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/trogon/navigation"
	collision "github.com/trogonengine/trogon/physics"
	"github.com/trogonengine/waterworks/game/components"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/settings"
)

// Command is an explicit recorded operation. A paused session still processes
// these at the input tick rate while its simulation clock is frozen.
type Command uint8

const (
	None Command = iota
	Pause
	Resume
	Master
	Music
	SFX
	Voice
	UI
	Drop
	ActivateSluice
	FailSluice
	RetrySluice
	ResetLevel
	BeginDialogue
)

// Frame is the device-independent action stream. Look is already in
// radians and includes the recording profile's sensitivity and inversion.
type Frame struct {
	Tick                       uint64
	Right, Forward, Yaw, Pitch float32
	Run, Interact, Hold        bool // Hold: interact is down
	Command                    Command
	Value                      float32
}

// Valid checks the command and numeric ranges independent of game state.
// Tick ordering and whether the command can run are checked separately.
func (f Frame) Valid() bool {
	return f.Command <= BeginDialogue && f.Value >= 0 && f.Value <= 1 &&
		math.Hypot(float64(f.Right), float64(f.Forward)) <= 1.000001 &&
		math.Abs(float64(f.Yaw)) <= 1e6 && math.Abs(float64(f.Pitch)) <= 1e6
}

// Actions applies input settings before recording, never on replay.
func Actions(m *core.ActionMap, a core.ActionSnapshot, p settings.Preferences, focusLost bool) Frame {
	const radiansPerUnit = .0025
	scale := float32(radiansPerUnit) * p.Sensitivity
	f := Frame{Tick: a.Tick, Right: a.MoveX, Forward: a.MoveY, Yaw: a.LookX * scale, Pitch: a.LookY * scale, Run: a.Down&m.Action("run") != 0, Interact: a.Pressed&m.Action("interact") != 0, Hold: a.Down&m.Action("interact") != 0}
	if a.Pressed&m.Action("drop") != 0 && !f.Interact {
		f.Command = Drop
	}
	if p.InvertY {
		f.Pitch = -f.Pitch
	}
	if a.Pressed&m.Action("pause") != 0 || focusLost && p.PauseUnfocused {
		return Frame{Tick: a.Tick, Command: Pause}
	}
	if a.Pressed&m.Action("resume") != 0 {
		return Frame{Tick: a.Tick, Command: Resume}
	}
	return f
}

// Session owns its app so render-only plugins never enter the replay header.
type Session struct {
	sluice    *sluiceLoad
	gallery   *galleryLoad
	depot     depotRuntime
	yard      yardRuntime
	dormant   dormantRooms
	actor     *keeperRig
	tender    *tenderRig
	blocks    []Block
	inventory *rooms.Stock
	seals     [2]Block
	core.BasePlugin
	driver         *script.Driver
	monitor        *script.Monitor
	tasks          *core.TaskGroup
	grid           nav.Grid
	patrol         Patrol
	jobs           *core.FixedJobs[nav.Path]
	app            *core.App
	w              *core.World
	startName      string // named spawn selected before tick one
	profile        settings.Preferences
	keeper         world.Entity
	hall           Hall
	scripts        *script.Scheduler
	pull, occupied bool
	doorOrigin     mgl32.Vec3
	gate           Block
	north, book    Block
	mapGate        Block
	boards         [4]Block
	contentHash    [32]byte
	frame          Frame
	dropTrace      *DropTrace // only set for the duration of StepDrop
	yaw, pitch     float32
	paused         bool
	audio          [5]float32
}

// New starts a fresh play world with the entry hall's authored geometry.
func New(seed uint64, p settings.Preferences) (*Session, error) {
	sources, err := rooms.Sources()
	if err != nil {
		return nil, err
	}
	return NewLevel(seed, p, sources)
}

// NewLevel instantiates an isolated simulation from the supplied scene
// bytes, including any unsaved edits provided by the editor.
func NewLevel(seed uint64, p settings.Preferences, sources *rooms.Bundle) (*Session, error) {
	return newLevel(seed, p, sources, nil)
}

func newLevel(seed uint64, p settings.Preferences, sources *rooms.Bundle, sluice *sluiceLoad) (*Session, error) {
	s := &Session{sluice: sluice, monitor: new(script.Monitor), profile: p, audio: [5]float32{p.Master, p.Music, p.SFX, p.Voice, p.UI}}
	yard, err := s.yardAssets()
	if err != nil {
		return nil, err
	}
	s.app = core.NewApp(store.NewSimulation(), yard, collision.New(), s)
	if err := s.app.SetSystemWorkers(systemWorkers()); err != nil {
		return nil, err
	}
	if err := s.app.Start(); err != nil {
		return nil, err
	}
	w, err := s.app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, Seed: seed})
	if err == nil {
		s.w = w

		err = s.load(sources)
	}
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// ID identifies the gameplay plugin in the replay manifest.
func (*Session) ID() string { return "waterworks" }
func (*Session) Requires() []core.Capability {
	return []core.Capability{world.Capability, physics.Capability}
}
func (s *Session) Build(app *core.App) error {
	// The game's components join every simulation, so a recording's schema
	// hash covers them whichever host replays it.
	if err := components.Register(app); err != nil {
		return err
	}
	// Both systems cast through the world's physics.Space and keep the
	// session's own state, neither of which a declaration names, so they
	// run alone when systems run in parallel.
	systems := app.MustResource[world.Systems]()
	if err := systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{Name: "hall.mechanisms", Before: []string{"world.propagate"}, Writes: core.Types(core.T[world.Transform]()), Alone: true},
		Run:  s.mechanisms,
	}); err != nil {
		return err
	}
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{Name: "keeper.move", After: []string{"world.propagate"}, Before: []string{physics.SystemStep}, Reads: core.Types(core.T[world.Transform]()), Writes: core.Types(core.T[physics.CharacterBody]()), Alone: true},
		Run:  s.move,
	})
}

func (s *Session) objects() world.Store { st, _ := world.StoreOf(s.w); return st }

// Block is a solid shared by simulation and presentation.
type Block struct {
	Room         uuid.UUID
	ID           uuid.UUID
	Name         string
	Center, Size mgl32.Vec3
	Rotation     mgl32.Quat
}

// InPumpHall reports membership by the authored scene GUID.
func (b Block) InPumpHall() bool { return b.Room == uuid.MustParse(pumpsGUID) }

func (b Block) IsDoor() bool { return b.ID == uuid.MustParse(doorID) }

func LevelBlocks() ([]Block, error) {
	sources, err := rooms.Sources()
	if err != nil {
		return nil, err
	}
	return DecodeBlocks(sources)
}
func DecodeBlocks(sources *rooms.Bundle) ([]Block, error) {
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			return nil, err
		}
	}
	if err := components.AddTypes(types); err != nil {
		return nil, err
	}
	var blocks []Block
	for index, data := range sources.Scenes {
		var room uuid.UUID
		if index < len(sources.SceneIDs) {
			room = sources.SceneIDs[index]
		}
		scene, err := world.ParseScene(data, types, nil)
		if err != nil {
			return nil, err
		}
		// Rack instances are compiled separately for the presentation
		// world. Only their solid frames enter the collision simulation.
		if len(scene.Instances) > 0 {
			stock, err := sources.Inventory(data)
			if err != nil {
				return nil, err
			}
			for _, r := range stock.Racks {
				blocks = append(blocks, Block{room, r.ID, "rack", r.Position.Add(mgl32.Vec3{0, 1.2, 0}), mgl32.Vec3{.6, 2.4, 14}, mgl32.QuatIdent()})
			}
			scene.Instances = nil
		}
		st := store.NewStore(types)
		if _, err := world.Instantiate(st, scene, core.ScenePersist); err != nil {
			return nil, err
		}
		for _, obj := range scene.Entities {
			for _, comp := range obj.Components {
				if comp.Name != "gfx.mesh_instance" {
					continue
				}
				e, _ := st.Lookup(obj.ID)
				tr, ok := st.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
				if !ok {
					return nil, fmt.Errorf("mesh %s has no transform", obj.ID)
				}
				var name string
				if n, ok := st.Get(e, world.NameComponentID).(*world.Name); ok {
					name = n.Text.String()
				}
				blocks = append(blocks, Block{room, obj.ID, name, tr.Position, tr.Scale, tr.Rotation})
			}
		}
	}
	return blocks, nil
}

func (s *Session) load(sources *rooms.Bundle) error {
	s.bindRooms()
	s.contentHash = rooms.ContentHash(sources)
	if err := s.loadKeeper(); err != nil {
		return err
	}
	var err error
	if s.tender, err = loadTender(); err != nil {
		return err
	}
	if s.sluice != nil {
		if err := s.sluice.split(sources); err != nil {
			return err
		}
	}
	blocks, err := DecodeBlocks(sources)
	if err != nil {
		return err
	}
	s.blocks = blocks
	s.inventory = sources.Stock
	for _, block := range blocks {
		if i := block.Seal(); i >= 0 {
			s.seals[i] = block
		}
		if block.IsLectern() {
			s.book = block
		}
		if block.IsMapGate() {
			s.mapGate = block
		}
		if block.IsNorthGate() {
			s.north = block
		}
		if block.IsGalleryGate() {
			s.gate = block
		}
		if i := block.BoardIndex(); i >= 0 {
			s.boards[i] = block
		}
		if block.IsDoor() {
			s.doorOrigin = block.Center
		}
	}
	if err := s.installBodies(blocks); err != nil {
		return err
	}
	if s.sluice != nil {
		s.gallery = newGalleryLoad(blocks)
	}
	s.keeper, err = s.spawn(uuid.MustParse("d288b276-bb12-426c-a58c-9d86c1158daf"), mgl32.Vec3{0, 0, 3.2})
	if err != nil {
		return err
	}
	body, err := s.objects().Add(s.keeper, physics.CharacterBodyComponentID)
	if err != nil {
		return err
	}
	body.(*physics.CharacterBody).Layer = 2
	body.(*physics.CharacterBody).Mask = 1 | 16 | 32
	if err := s.initDepot(blocks); err != nil {
		return err
	}
	if err := s.initYard(blocks); err != nil {
		return err
	}
	if err := s.initHall(); err != nil {
		return err
	}
	if err := s.initPatrol(blocks); err != nil {
		return err
	}
	return s.w.AddStateHashSource("keeper.camera", func(h *core.StateHasher) { h.Float32(s.yaw); h.Float32(s.pitch) })
}

func (s *Session) spawn(id uuid.UUID, pos mgl32.Vec3) (world.Entity, error) {
	e, err := s.objects().Spawn(id)
	if err != nil {
		return e, err
	}
	c, err := s.objects().Add(e, world.TransformComponentID)
	if err == nil {
		c.(*world.Transform).Position = pos
	}
	return e, err
}

func (s *Session) move(ctx *core.SystemCtx, w *core.World, st world.Store) {
	if w != s.w {
		return
	}
	f := s.frame
	s.yaw = float32(math.Remainder(float64(s.yaw+f.Yaw), 2*math.Pi))
	s.pitch = min(max(s.pitch+f.Pitch, -1.3), 1.3)
	sin, cos := math.Sincos(float64(s.yaw))
	x := float64(float64(f.Right)*cos) + float64(float64(f.Forward)*sin)
	z := float64(float64(f.Right)*sin) - float64(float64(f.Forward)*cos)
	speed := 1.6
	if f.Run {
		speed = 4.5
	}
	scale := speed / max(1, math.Hypot(x, z))
	b := world.Write[physics.CharacterBody](ctx, st).Get(s.keeper)
	b.Velocity[0] = float32(x * scale)
	b.Velocity[2] = float32(z * scale)
	b.Velocity[1] -= float32(18 * ctx.Time().TickSeconds())
	s.patrolTick(ctx, st)
}

// Step accepts exactly one sequential input frame including menu ticks.
func (s *Session) Step(f Frame) error {
	if f.Tick != s.frame.Tick+1 || !f.Valid() {
		return fmt.Errorf("invalid action frame %d after %d", f.Tick, s.frame.Tick)
	}
	if f.Command == BeginDialogue {
		line := s.TenderDialogue()
		if line == 0 {
			return fmt.Errorf("no tender dialogue at tick %d", f.Tick)
		}
		s.patrol.spoken, s.patrol.active = line, line
		s.paused = true
	} else if f.Command > Drop || s.sluice != nil && s.sluice.phase == loadFailed {
		if err := s.transition(f); err != nil {
			return err
		}
		if f.Command == ResetLevel {
			s.frame = f
			return nil
		}
	}
	s.frame = f
	switch f.Command {
	case Pause:
		s.paused = true
	case Resume:
		if s.patrol.active != 0 {
			// The continue button may also be bound to a world action.
			s.frame = Frame{Tick: f.Tick, Command: Resume}
			s.patrol.active = 0
		}
		s.paused = false
	case Master, Music, SFX, Voice, UI:
		s.audio[f.Command-Master] = f.Value
	}
	if s.paused {
		return nil
	}
	if err := (core.ManualDriver{}).Step(s.app); err != nil {
		return err
	}
	s.animate()
	s.animateTender()
	if s.sluice != nil {
		if err := s.updateSluice(); err != nil {
			return err
		}
	}
	return s.updateGallery()
}

func (s *Session) Header() core.ReplayHeader {
	h := core.NewReplayHeader(s.app, s.w)
	h.PakHash = s.contentHash
	return h
}
func (s *Session) Paused() bool { return s.paused }
func (s *Session) Tick() uint64 { return s.frame.Tick }
func (s *Session) Position() mgl32.Vec3 {
	return s.objects().Get(s.keeper, world.TransformComponentID).(*world.Transform).Position
}
func (s *Session) Angles() (float32, float32) { return s.yaw, s.pitch }
func (s *Session) Hash() uint64 {
	h := core.NewStateHasher(s.w.StateHash())
	h.Bool(s.paused)
	s.dormant.hash(&h)
	if l := s.sluice; l != nil {
		h.Uint64(uint64(l.phase))
		h.Uint64(l.requested)
		h.UUID(s.hall.FuseRoom)
	}
	if g := s.gallery; g != nil && g.away {
		h.String("waterworks.gallery.away")
	}
	for _, v := range s.audio {
		h.Float32(v)
	}
	return h.Sum64()
}

// UseWindowDriver isolates iter.Pull from window hosts that take
// different OS-thread locks around update and shutdown.
func (s *Session) UseWindowDriver() error {
	if s.Tick() != 0 || s.driver != nil {
		return fmt.Errorf("window driver requires a fresh session")
	}
	d, err := script.NewDriver(s.tasks)
	s.driver = d
	return err
}

func (s *Session) Close() error {
	if s.scripts != nil {
		s.driver.Stop(s.scripts)
		s.scripts = nil
	}
	return s.app.Shutdown()
}

func (s *Session) SimulationTick() uint64 { return s.app.Clock().Tick() }

func (s *Session) ScriptMonitor() *script.Monitor { return s.monitor }

// Seed identifies the world for tick-keyed presentation effects.
func (s *Session) Seed() uint64 { return s.w.Seed() }

// Blocks returns the immutable geometry resolved for this session.
func (s *Session) Blocks() []Block { return s.blocks }

// ObserveScripts keeps the host watchdog attached when Play creates a new
// session. Install it before the first worker resume.
func (s *Session) ObserveScripts(m *script.Monitor) error {
	if s.Tick() != 0 || m == nil {
		return fmt.Errorf("script monitor requires a fresh session")
	}
	s.monitor = m
	s.scripts.Monitor = m
	return nil
}

// StartScript schedules work on an existing owner at the next fixed tick.
func (s *Session) StartScript(owner uuid.UUID, name string, fn func(*script.Ctx)) error {
	if _, ok := s.objects().Lookup(owner); !ok {
		return fmt.Errorf("missing script owner %s", owner)
	}
	s.scripts.Start(owner, name, fn)
	return nil
}
