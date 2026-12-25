package session

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/cmd/internal/dbus/dbustest"
)

// host is an App whose window driver reports state before every frame, as
// the real one does.
type host struct {
	t     *testing.T
	app   *core.App
	p     *Plugin
	state core.AppState
	clock atomic.Int64
	last  core.AppState
	turns int // transitions into AppSuspended a frame statistic would show
}

func start(t *testing.T, cfg Config) *host {
	t.Helper()
	h := &host{t: t}
	cfg.now = func() time.Time { return time.Unix(0, h.clock.Load()) }
	if cfg.PowerSupply == "" {
		cfg.PowerSupply = t.TempDir()
	}
	h.p = New(cfg)
	h.app = core.NewApp(h.p)
	if err := h.app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return h
}

// frame runs one 60 Hz frame and returns the ticks it ran.
func (h *host) frame() uint64 {
	h.t.Helper()
	before := h.app.Time().Tick
	if err := h.app.SetAppState(h.state); err != nil {
		h.t.Fatal(err)
	}
	h.clock.Add(int64(time.Second / 60))
	if err := h.app.Frame(time.Second/60 + time.Microsecond); err != nil {
		h.t.Fatal(err)
	}
	st := h.app.AppState()
	if st == core.AppSuspended && h.last != st {
		h.turns++
	}
	h.last = st
	return h.app.Time().Tick - before
}

// until runs frames until the app state is st.
func (h *host) until(st core.AppState) {
	h.t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		h.frame()
		if h.app.AppState() == st {
			return
		}
		if time.Now().After(end) {
			h.t.Fatalf("app state %s, want %s", h.app.AppState(), st)
		}
	}
}

// TestSuspendHoldsSimulation: from PrepareForSleep(true) to
// PrepareForSleep(false) there is one Suspended transition and no tick, and
// the first frame after it catches nothing up.
func TestSuspendHoldsSimulation(t *testing.T) {
	bus := dbustest.Start(t)
	h := start(t, Config{})
	bus.WaitMatches(4)
	for range 3 {
		h.frame()
	}
	if h.app.Time().Tick == 0 || h.p.TakePause() {
		t.Fatal("not running before the sleep")
	}
	bus.PrepareForSleep(true)
	h.until(core.AppSuspended)
	tick := h.app.Time().Tick
	for range 120 {
		if n := h.frame(); n != 0 || h.app.AppState() != core.AppSuspended || h.app.Rendering() {
			t.Fatalf("%d ticks in state %s while asleep", n, h.app.AppState())
		}
	}
	bus.PrepareForSleep(false)
	h.until(core.AppActive)
	if n := h.app.Time().Tick - tick; n > 1 {
		t.Fatalf("%d ticks in the first frame after the sleep", n)
	}
	if h.turns != 1 || h.p.Stats().Suspends != 1 || !h.p.Stats().Logind {
		t.Fatalf("%d transitions, stats %+v", h.turns, h.p.Stats())
	}
	if !h.p.TakePause() || h.p.TakePause() {
		t.Fatal("want exactly one pause request")
	}
}

// TestShortSleepStillSuspends: both edges arriving between two frames still
// give one suspended frame, so that audio reopens its device.
func TestShortSleepStillSuspends(t *testing.T) {
	h := start(t, Config{})
	h.frame()
	h.p.setAsleep(true)
	h.p.setAsleep(false)
	h.frame()
	if h.app.AppState() != core.AppSuspended {
		t.Fatal(h.app.AppState())
	}
	h.frame()
	if h.app.AppState() != core.AppActive || h.p.Stats().Suspends != 1 {
		t.Fatal(h.app.AppState(), h.p.Stats())
	}
}

// TestLockPauses: a Lock signal for this session suspends the app and asks
// for one pause. The suspension ends with the Unlock signal, with the lock
// screen clearing LockedHint, or with the window having the focus again.
func TestLockPauses(t *testing.T) {
	for _, tc := range []struct {
		name         string
		lock, unlock func(*dbustest.Logind, *host)
	}{
		{"signals",
			func(l *dbustest.Logind, _ *host) { l.Lock(dbustest.SessionPath) },
			func(l *dbustest.Logind, h *host) { l.Unlock(dbustest.SessionPath) }},
		{"password typed at the lock screen",
			func(l *dbustest.Logind, _ *host) { l.Lock(dbustest.SessionPath); l.SetLockedHint(true) },
			func(l *dbustest.Logind, h *host) { l.SetLockedHint(false) }},
		// A Get issued after both property changes sees only the final
		// false value, even if the Lock signal arrived in an earlier frame.
		{"lock cleared before first hint read",
			func(l *dbustest.Logind, _ *host) { l.Lock(dbustest.SessionPath) },
			func(l *dbustest.Logind, _ *host) { l.SetLockedHint(false) }},
		{"locked by the desktop itself",
			func(l *dbustest.Logind, _ *host) { l.SetLockedHint(true) },
			func(l *dbustest.Logind, h *host) { l.SetLockedHint(false) }},
		{"focus returns",
			func(l *dbustest.Logind, _ *host) { l.Lock(dbustest.SessionPath) },
			func(l *dbustest.Logind, h *host) { h.state = core.AppActive }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := dbustest.Start(t)
			h := start(t, Config{})
			bus.WaitMatches(4)
			h.frame()
			tc.lock(bus, h)
			h.until(core.AppSuspended)
			h.state = core.AppUnfocused // the lock screen has the focus
			for range 300 {
				if n := h.frame(); n != 0 || h.app.AppState() != core.AppSuspended {
					t.Fatalf("%d ticks in state %s while locked", n, h.app.AppState())
				}
			}
			if !h.p.TakePause() || h.p.TakePause() {
				t.Fatal("want exactly one pause request")
			}
			tc.unlock(bus, h)
			h.until(h.state)
			if h.turns != 1 {
				t.Fatalf("%d transitions", h.turns)
			}
		})
	}
}

// TestOtherSessionsLock: another user's session locking does not matter.
func TestOtherSessionsLock(t *testing.T) {
	bus := dbustest.Start(t)
	h := start(t, Config{})
	bus.WaitMatches(4)
	bus.Lock("/org/freedesktop/login1/session/_99")
	bus.PrepareForSleep(true) // arrives after the lock signal
	h.until(core.AppSuspended)
	bus.PrepareForSleep(false)
	h.until(core.AppActive)
	if h.turns != 1 {
		t.Fatalf("%d transitions", h.turns)
	}
}

// TestStaleSessionID: a process that outlived the session it was started in
// follows the user's present one.
func TestStaleSessionID(t *testing.T) {
	t.Setenv("XDG_SESSION_ID", dbustest.StaleSession)
	bus := dbustest.Start(t)
	h := start(t, Config{})
	bus.WaitMatches(4)
	bus.Lock(dbustest.SessionPath)
	h.until(core.AppSuspended)
}

// TestNoLogind: without a bus, without a session, or after the bus goes
// away, the game runs on.
func TestNoLogind(t *testing.T) {
	t.Run("no bus", func(t *testing.T) {
		t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "none"))
		h := start(t, Config{})
		for range 10 {
			h.frame()
		}
		if h.app.Time().Tick == 0 || h.turns != 0 || h.p.Stats().Logind {
			t.Fatal(h.app.Time().Tick, h.turns, h.p.Stats())
		}
	})
	t.Run("no session", func(t *testing.T) {
		bus := dbustest.Start(t)
		bus.NoSession()
		h := start(t, Config{})
		bus.WaitMatches(1)
		bus.PrepareForSleep(true)
		h.until(core.AppSuspended)
	})
	t.Run("bus lost while locked", func(t *testing.T) {
		bus := dbustest.Start(t)
		h := start(t, Config{})
		bus.WaitMatches(4)
		bus.Lock(dbustest.SessionPath)
		h.until(core.AppSuspended)
		h.state = core.AppUnfocused
		bus.Disconnect()
		h.until(core.AppUnfocused)
	})
}

// TestHeadlessStateRestored: with no window driver to report a state, the
// app gets its last one back.
func TestHeadlessStateRestored(t *testing.T) {
	h := start(t, Config{})
	h.p.setAsleep(true)
	step := func() {
		t.Helper()
		if err := h.app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	step()
	step()
	if h.app.AppState() != core.AppSuspended {
		t.Fatal(h.app.AppState())
	}
	h.p.setAsleep(false)
	step()
	if h.app.AppState() != core.AppActive {
		t.Fatal(h.app.AppState())
	}
}

func supply(t *testing.T, dir, name string, attrs map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	for k, v := range attrs {
		if err := os.WriteFile(filepath.Join(dir, name, k), []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOnBattery(t *testing.T) {
	type attrs = map[string]string
	full := attrs{"type": "Battery", "scope": "System", "status": "Full"}
	draining := attrs{"type": "Battery", "status": "Discharging"}
	for _, tc := range []struct {
		name     string
		supplies map[string]attrs
		want     bool
	}{
		{"desktop", nil, false},
		{"plugged in", map[string]attrs{"AC": {"type": "Mains", "online": "1"}, "BAT0": full}, false},
		{"unplugged", map[string]attrs{"AC": {"type": "Mains", "online": "0"}, "BAT0": draining}, true},
		{"no adapter node", map[string]attrs{"BAT0": draining}, true},
		{"two batteries, one in use", map[string]attrs{"BAT0": full, "BAT1": draining}, true},
		{"weak USB-C charger", map[string]attrs{"ucsi0": {"type": "USB", "online": "1"}, "BAT0": draining}, false},
		{"a wireless pad on a desktop", map[string]attrs{"pad": {"type": "Battery", "scope": "Device", "status": "Discharging"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, a := range tc.supplies {
				supply(t, dir, name, a)
			}
			if got := onBattery(dir); got != tc.want {
				t.Fatalf("on battery %v", got)
			}
		})
	}
	if onBattery(filepath.Join(t.TempDir(), "none")) {
		t.Fatal("a missing directory counts as a battery")
	}
}

// TestBatteryFlagFollowsSysfs: pulling the plug while the game runs sets
// the flag.
func TestBatteryFlagFollowsSysfs(t *testing.T) {
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "none"))
	dir := t.TempDir()
	supply(t, dir, "AC", map[string]string{"type": "Mains", "online": "1"})
	supply(t, dir, "BAT0", map[string]string{"type": "Battery", "status": "Charging"})
	h := start(t, Config{PowerSupply: dir, PowerPoll: 5 * time.Millisecond})
	if h.p.OnBattery() {
		t.Fatal("on battery while charging")
	}
	supply(t, dir, "BAT0", map[string]string{"status": "Discharging"})
	supply(t, dir, "AC", map[string]string{"online": "0"})
	for end := time.Now().Add(5 * time.Second); !h.p.OnBattery(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the flag did not follow")
		}
	}
}

// TestLiveLogind subscribes to the machine's own logind and changes
// nothing: it proves the calls and match rules against a real bus.
func TestLiveLogind(t *testing.T) {
	if os.Getenv("SESSION_LIVE") == "" {
		t.Skip("set SESSION_LIVE=1 to subscribe to this machine's logind")
	}
	h := start(t, Config{PowerSupply: "/sys/class/power_supply"})
	for end := time.Now().Add(3 * time.Second); !h.p.Stats().Logind; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not connected to logind")
		}
	}
	if h.frame(); h.app.AppState() != core.AppActive {
		t.Fatal(h.app.AppState())
	}
	t.Logf("on battery: %v", h.p.OnBattery())
}
