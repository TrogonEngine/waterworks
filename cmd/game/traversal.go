//go:build dev

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	audio "github.com/trogonengine/trogon/mixer"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// A traversal starts with the main menu still open. Only device events
// cross from the planning session into the measured one. In particular
// the real room loader owns every activation tick.
type traversal struct {
	client                                             *client
	music                                              *audio.Stream
	musicRate                                          int
	activated, atActivation, atUnload, atReload        uint64
	routeTick, routeHash                               uint64
	hold, routeSpan                                    time.Duration
	frames                                             []session.Frame
	sim                                                *session.Session
	origin                                             mgl32.Vec3
	start, control, plate, opening, unloaded, reloaded uint64
	startAt, plateAt                                   time.Time
	controlWait, doorWait                              time.Duration
	// The store's airlock: the outer seal's trigger, the inner seal's
	// first movement and full opening, and the frames presented from the
	// trigger until the racks finished streaming in (§16.4 room 5).
	vestibule, innerStart, innerOpen, racksIn uint64
	vestibuleAt                               time.Time
	innerStartWait, innerOpenWait             time.Duration
	loading                                   bool
	loadFrames, loadHitches                   int64
	loadWorst                                 time.Duration
	peakEntities, peakStoreEntities           int
	next                                      int
	running, done                             bool
	err                                       error
}

// Limit an incomplete route independently of any requested soak. Failed
// routes must return promptly even if a ten-minute hold was requested.
func (tr *traversal) finished(elapsed time.Duration) bool {
	if !tr.done {
		return elapsed >= time.Minute
	}
	if tr.routeSpan == 0 {
		tr.routeSpan = elapsed
	}
	return tr.err != nil || elapsed-tr.routeSpan >= tr.hold
}

func (tr *traversal) consumed() uint64 {
	if tr.music == nil {
		return 0
	}
	return tr.music.ConsumedFrames()
}

func planTraversal(sc autopilot.Scenario) ([]session.Frame, error) {
	s, err := session.NewStreaming(sc.Seed, settings.Defaults("en"))
	if err != nil {
		return nil, err
	}
	defer s.Close()
	frames := make([]session.Frame, 0, 2048)
	pilot := autopilot.Offline(s, func(f session.Frame) error {
		if f.Command != session.None && f.Command != session.ActivateSluice || f.Pitch != 0 {
			return fmt.Errorf("unsupported traversal action at tick %d", f.Tick)
		}
		if err := s.Step(f); err != nil {
			return err
		}
		f.Command = session.None
		frames = append(frames, f)
		return nil
	})
	if err := pilot.Run(sc, false); err != nil {
		return nil, err
	}
	return frames, nil
}

func (b *benchRun) installTraversal(app *core.App, s *session.Session, sc autopilot.Scenario) error {
	tr := b.traversal
	frames, err := planTraversal(sc)
	if err != nil {
		return err
	}
	tr.sim, tr.frames, tr.origin = s, frames, s.Position()
	if err = b.install(app); err != nil {
		return err
	}
	return app.AddSystem(core.FixedUpdate, core.System{Name: "bench.traverse", After: []string{"client.controls"}, Run: func(ctx *core.SystemCtx) {
		if b.previous != 0 && !tr.done {
			tr.advance(app.Input(), ctx.Time().Tick, time.Now())
			// The presentation world holds every live entity of the rooms.
			if tr.client != nil && tr.client.view != nil {
				if st, ok := world.StoreOf(tr.client.view); ok {
					tr.entities(st.Len())
				}
			}
		}
	}})
}

func (tr *traversal) advance(in *core.Input, tick uint64, now time.Time) {
	send := func(e core.InputEvent) {
		e.Source = core.SourceAgent
		if !in.PushAt(e, now) {
			tr.err = fmt.Errorf("input rejected at tick %d", tick)
			tr.done = true
		}
	}
	key := func(code uint16, kind core.InputKind) {
		send(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: code})
	}
	tap := func(code uint16) { key(code, core.InputPress); key(code, core.InputRelease) }
	if tr.start == 0 {
		tap(platform.KeyEnter)
		tr.start = tick + 1
		return
	}
	if tick == tr.start {
		tr.startAt = now
	}
	s := tr.sim
	h := s.Hall()
	pos := s.Position()
	if tr.control == 0 && !s.LoadingIndicator() && (pos[0] != tr.origin[0] || pos[2] != tr.origin[2]) {
		tr.control = tick
		tr.controlWait = now.Sub(tr.startAt)
	}
	if h.OnPlate && tr.plate == 0 {
		tr.plate, tr.plateAt = tick, now
	}
	if h.Door > 0 && tr.opening == 0 {
		tr.opening = tick
		tr.doorWait = now.Sub(tr.plateAt)
	}
	tr.airlock(tick, now)
	if tr.activated == 0 && s.SluiceActive() {
		tr.activated, tr.atActivation = tick, tr.consumed()
	}
	if tr.opening != 0 && !s.SluiceActive() && tr.unloaded == 0 {
		tr.unloaded, tr.atUnload = tick, tr.consumed()
	}
	if tr.unloaded != 0 && s.SluiceActive() && tr.reloaded == 0 {
		tr.reloaded, tr.atReload = tick, tr.consumed()
	}
	if tr.next == len(tr.frames) {
		// Several simulation steps can share the last image. Snapshot
		// here after controls consumed the final input, before any
		// remaining steps of the frame or an optional soak.
		tr.routeTick, tr.routeHash = s.Tick(), s.Hash()
		if tr.hold > 0 {
			for code := range uint16(2) {
				send(core.InputEvent{Device: core.DeviceGamepad, Kind: core.InputAxis, Code: code})
			}
			if tr.running {
				key(platform.KeyLeftShift, core.InputRelease)
			}
		}
		tr.done = true
		return
	}
	f := tr.frames[tr.next]
	tr.next++
	send(core.InputEvent{Device: core.DeviceGamepad, Kind: core.InputAxis, Code: 0, X: f.Right})
	send(core.InputEvent{Device: core.DeviceGamepad, Kind: core.InputAxis, Code: 1, X: -f.Forward})
	if f.Run != tr.running {
		kind := core.InputRelease
		if f.Run {
			kind = core.InputPress
		}
		key(platform.KeyLeftShift, kind)
		tr.running = f.Run
	}
	if f.Interact {
		tap(platform.KeyE)
	}
	if f.Yaw != 0 {
		send(core.InputEvent{Device: core.DeviceMouse, Kind: core.InputMotion, X: f.Yaw / .0025})
	}
}

// airlock times the vestibule on the way into the store: the outer seal
// starts opening on its trigger; the inner seal opens once the outer one
// has closed. The load window runs from the trigger until no rack is
// left to stream.
func (tr *traversal) airlock(tick uint64, now time.Time) {
	h := tr.sim.Hall().Store
	if tr.vestibule == 0 && h.ToStore && h.Doors[0] > 0 {
		tr.vestibule, tr.vestibuleAt, tr.loading = tick, now, true
	}
	if tr.vestibule == 0 {
		return
	}
	if tr.innerStart == 0 && h.Doors[1] > 0 {
		tr.innerStart, tr.innerStartWait = tick, now.Sub(tr.vestibuleAt)
	}
	if tr.innerOpen == 0 && h.Doors[1] == 30 {
		tr.innerOpen, tr.innerOpenWait = tick, now.Sub(tr.vestibuleAt)
	}
	if tr.loading && tr.innerOpen != 0 && tr.client != nil && !tr.client.room.Streaming(tr.sim) {
		tr.racksIn, tr.loading = tick, false
	}
}

func (tr *traversal) entities(n int) {
	tr.peakEntities = max(tr.peakEntities, n)
	if tr.vestibule != 0 && tr.unloaded == 0 {
		tr.peakStoreEntities = max(tr.peakStoreEntities, n)
	}
}

// presented counts a frame of the store's load window; a frame over
// twice the 16.7 ms budget is a hitch.
func (tr *traversal) presented(period time.Duration) {
	if !tr.loading {
		return
	}
	tr.loadFrames++
	tr.loadWorst = max(tr.loadWorst, period)
	if period > 33333333 {
		tr.loadHitches++
	}
}

func (tr *traversal) metrics(r map[string]int64) {
	r["new_game_tick"] = int64(tr.start)
	r["control_tick"] = int64(tr.control)
	r["new_game_to_control_ns"] = int64(tr.controlWait)
	r["plate_tick"] = int64(tr.plate)
	r["opening_tick"] = int64(tr.opening)
	r["door_wait_ns"] = int64(tr.doorWait)
	r["activation_tick"] = int64(tr.activated)
	r["unload_tick"] = int64(tr.unloaded)
	r["reload_tick"] = int64(tr.reloaded)
	r["route_span_ns"] = int64(tr.routeSpan)
	r["peak_live_entities"] = int64(tr.peakEntities)
	if tr.vestibule != 0 {
		r["vestibule_trigger_tick"] = int64(tr.vestibule)
		r["inner_seal_start_tick"] = int64(tr.innerStart)
		r["inner_seal_open_tick"] = int64(tr.innerOpen)
		r["inner_seal_start_ns"] = int64(tr.innerStartWait)
		r["inner_seal_open_ns"] = int64(tr.innerOpenWait)
		r["racks_streamed_tick"] = int64(tr.racksIn)
		r["store_load_frames"] = tr.loadFrames
		r["store_load_hitches"] = tr.loadHitches
		r["store_load_worst_ns"] = int64(tr.loadWorst)
		r["peak_store_entities"] = int64(tr.peakStoreEntities)
	}
	r["requested_hold_ns"] = int64(tr.hold)
	if tr.music != nil {
		r["music_rate_hz"] = int64(tr.musicRate)
		r["music_frames_at_activation"] = int64(tr.atActivation)
		if tr.unloaded != 0 {
			r["music_frames_at_unload"] = int64(tr.atUnload)
		}
		if tr.reloaded != 0 {
			r["music_frames_at_reload"] = int64(tr.atReload)
		}
		r["music_frames_at_end"] = int64(tr.consumed())
		r["music_starvations"] = int64(tr.music.Starvations())
	}
}

// Collect device totals after shutdown, including menu warmup and final
// callbacks. Never turn an unavailable server counter into a measured zero.
func traversalAudio(out *audio.Output) map[string]uint64 {
	if out == nil {
		return nil
	}
	s := out.Stats()
	r := map[string]uint64{
		"device_frames": s.DeviceFrames, "silent_frames": s.SilentFrames,
		"starts": s.Starts, "start_failures": s.StartFailures, "device_losses": s.Losses,
		"dropped_commands": out.Mixer.Dropped(), "voice_steals": out.Mixer.Steals(),
		"stream_starvations": out.Mixer.Starvations(),
	}
	if n, measured := audioUnderruns(out); measured {
		r["underruns"] = n
	}
	return r
}

func (b *benchRun) reportTraversal() error {
	tr := b.traversal
	if tr.err != nil {
		return tr.err
	}
	if !tr.done || tr.control <= tr.start || tr.plate == 0 || tr.activated == 0 || tr.opening < tr.plate || !tr.sim.Hall().Pumps {
		return fmt.Errorf("traversal incomplete at input %d: %v", tr.next, b.results[0])
	}
	if b.room == "refgame.r5.find" && (!tr.sim.Hall().Store.Analysed || tr.unloaded == 0 || tr.reloaded <= tr.unloaded) {
		return fmt.Errorf("store traversal missed the return or sample analysis")
	}
	if b.room == "refgame.r5.find" && (tr.innerOpen == 0 || tr.racksIn == 0) {
		return fmt.Errorf("store traversal never opened the inner seal or finished streaming the racks")
	}
	w := b.win.Stats()
	totals := traversalAudio(tr.client.output)
	unmeasured := []string{"exact present timestamp", "driver VRAM", "cold start", "light pops"}
	if _, ok := totals["underruns"]; !ok {
		unmeasured = append(unmeasured, "audio device underruns")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"test": b.room, "informal": true, "warmup_seconds": 10, "method": "single live traversal after menu warmup, injected device events, post-present update intervals, fixed-tick observations",
		"gpu": b.caps.Adapter, "driver": b.caps.Driver, "backend": b.caps.Backend, "preset": b.preset, "width": w.SurfaceW, "height": w.SurfaceH,
		"governor": sysValue("/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor"), "power": powerSource(), "package_millidegrees_start_end": b.temps,
		"run": b.results[0], "ticks_per_image": b.histograms[0], "session_ticks": tr.routeTick, "hash": fmt.Sprintf("%016x", tr.routeHash),
		"shutdown_ticks": tr.sim.Tick(), "shutdown_hash": fmt.Sprintf("%016x", tr.sim.Hash()),
		"audio_including_warmup": totals, "unmeasured": unmeasured,
	})
}
