// Package session follows the desktop session the game runs in: the system
// going to sleep, the session being locked, and running on battery (§13
// M6.8, §15.11). On Linux, sleep and lock come from logind over D-Bus and
// the power state from sysfs. Elsewhere, and without logind, the plugin
// reports nothing and the frame clamp of §15.1 is all that handles a long
// sleep.
//
// It is not game/session, which is the simulation.
package session

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/core"
)

// SystemName is the PreUpdate system that sets the app state.
const SystemName = "session.state"

// lockGrace is how long after a lock request a window with input focus
// still counts as locked. A lock screen takes the focus well within it. If
// the window has the focus after that, either no lock screen came or the
// user is back, whatever the session manager said.
const lockGrace = 2 * time.Second

// Config configures the plugin. The zero Config is the default.
type Config struct {
	Logger *slog.Logger // nil discards
	// Before names PreUpdate systems that read the app state and so must
	// run after the plugin has set it.
	Before []string
	// PowerSupply is the sysfs directory of power supplies; empty means
	// /sys/class/power_supply.
	PowerSupply string
	// PowerPoll is the time between two readings of the power state; zero
	// means 5 seconds.
	PowerPoll time.Duration

	now func() time.Time
}

// Stats are the plugin's counters.
type Stats struct {
	Suspends uint64 // transitions into AppSuspended
	Logind   bool   // connected to logind
}

// Plugin holds the App in [core.AppSuspended] while the system sleeps or
// the session is locked. Core then runs no tick and draws nothing.
type Plugin struct {
	core.BasePlugin
	cfg Config
	log *slog.Logger

	mu       sync.Mutex
	asleep   bool
	locked   bool
	lockedAt time.Time
	// missed is a sleep or lock no frame has seen yet. Both edges of a
	// sleep can arrive between two frames; the transition still happens,
	// so that audio reopens its device.
	missed bool
	stats  Stats

	battery atomic.Bool
	pause   atomic.Bool

	// Frame goroutine only.
	holding bool
	host    core.AppState // the state the frame driver last reported
}

// New returns the plugin.
func New(cfg Config) *Plugin {
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.PowerSupply == "" {
		cfg.PowerSupply = "/sys/class/power_supply"
	}
	if cfg.PowerPoll <= 0 {
		cfg.PowerPoll = 5 * time.Second
	}
	if cfg.now == nil {
		cfg.now = time.Now
	}
	return &Plugin{cfg: cfg, log: cfg.Logger}
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "waterworks.session" }

// Build implements [core.Plugin].
func (p *Plugin) Build(app *core.App) error {
	return app.AddSystem(core.PreUpdate, core.System{
		Name: SystemName, Before: p.cfg.Before,
		Run: func(*core.SystemCtx) { p.update(app) },
	})
}

// Init implements [core.Plugin]. Neither a missing logind nor a missing
// battery is an error.
func (p *Plugin) Init(app *core.App) error {
	g, err := app.NewTaskGroup("waterworks.session", nil)
	if err != nil {
		return err
	}
	p.battery.Store(onBattery(p.cfg.PowerSupply))
	if err := g.Go("power", p.watchPower); err != nil {
		return err
	}
	return g.Go("logind", func(ctx context.Context) error {
		err := p.watchLogind(ctx)
		// Nothing will report the end of a sleep or a lock any more.
		p.mu.Lock()
		p.asleep, p.locked, p.stats.Logind = false, false, false
		p.mu.Unlock()
		if ctx.Err() == nil {
			p.log.Info("session: no sleep or lock signals", "err", err)
		}
		return nil
	})
}

// OnBattery reports whether the computer runs on battery power, for the
// frame cap. It is safe to call from any goroutine.
func (p *Plugin) OnBattery() bool { return p.battery.Load() }

// TakePause reports, once per suspension, that the game should pause: the
// player comes back to a paused game after a lock or a sleep. The request
// waits for the first tick after the suspension, because no tick runs
// during it.
func (p *Plugin) TakePause() bool { return p.pause.Swap(false) }

// Stats returns the counters. It is safe to call from any goroutine.
func (p *Plugin) Stats() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

func (p *Plugin) setAsleep(v bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asleep = v
	p.missed = p.missed || v
}

func (p *Plugin) setLocked(v bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v && !p.locked {
		p.lockedAt = p.cfg.now()
	}
	p.locked = v
	p.missed = p.missed || v
}

// update sets the app state for the frame. A window driver reports its own
// state before every update half, so the suspension is set again in each
// frame; a driver that reports nothing gets its last state back at the end.
func (p *Plugin) update(app *core.App) {
	if st := app.AppState(); st != core.AppSuspended || !p.holding {
		p.host = st
	}
	p.mu.Lock()
	if p.locked && p.host == core.AppActive && p.cfg.now().Sub(p.lockedAt) >= lockGrace {
		p.locked = false
	}
	suspend := p.asleep || p.locked || p.missed
	p.missed = false
	if suspend && !p.holding {
		p.stats.Suspends++
		p.pause.Store(true)
	}
	p.mu.Unlock()

	was := p.holding
	p.holding = suspend
	if suspend {
		_ = app.SetAppState(core.AppSuspended) // a known state never fails
	} else if was && app.AppState() == core.AppSuspended {
		_ = app.SetAppState(p.host)
	}
}
