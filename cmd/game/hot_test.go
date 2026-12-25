//go:build dev && unix

package main

import (
	"bufio"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/ui/hot"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// tool is "uiscreen run" for one program.
type tool struct {
	conn net.Conn
	got  chan hot.Message
}

func newTool(t *testing.T, state func() hotState) *tool {
	t.Helper()
	name := filepath.Join(t.TempDir(), "s")
	l, err := net.Listen("unix", name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	t.Setenv(hot.Env, name)
	to := &tool{got: make(chan hot.Message, 64)}
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		to.conn = conn
		defer conn.Close()
		in := json.NewDecoder(bufio.NewReader(conn))
		for {
			var m hot.Message
			if in.Decode(&m) != nil {
				return
			}
			if m.Do == hot.Load {
				b, _ := json.Marshal(state())
				_ = json.NewEncoder(conn).Encode(hot.Message{Do: hot.State, State: b})
			}
			to.got <- m
		}
	}()
	return to
}

// wait returns the next message about do.
func (to *tool) wait(t *testing.T, do string) hot.Message {
	t.Helper()
	for {
		select {
		case m := <-to.got:
			if m.Do == do {
				return m
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %q from the game", do)
		}
	}
}

// rebuilt is a new build that gets the states in turn, the last one again
// and again.
func rebuilt(t *testing.T, lock string, states ...func() hotState) (*nullGame, *tool) {
	t.Helper()
	to := newTool(t, func() hotState {
		s := states[0]()
		if len(states) > 1 {
			states = states[1:]
		}
		return s
	})
	g := savedGame(t, t.TempDir())
	f, err := g.dev.takeLock(lock)
	if err != nil {
		t.Fatal(err)
	}
	if f != nil {
		t.Cleanup(func() { f.Close() })
	}
	t.Cleanup(func() {
		if err := g.dev.close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(func() {
		if to.conn != nil {
			to.conn.Close()
		}
	})
	h := &g.dev.hot
	h.start(g.client)
	h.program.Serve(hot.Options{Save: func() any { return g.hotState() }})
	for deadline := time.Now().Add(20 * time.Second); !h.back || g.incoming != nil; {
		if time.Now().After(deadline) {
			t.Fatal("the game never went on")
		}
		g.step()
		g.pollLoad()
		h.update(g.client)
		time.Sleep(time.Millisecond)
	}
	return g, to
}

// TestHotRebuild: a new build goes on at the tick, the place and the menu of
// the old one, also with what was played while it loaded, and takes the lock
// when the old one has ended.
func TestHotRebuild(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "lock")
	held, err := lockInstance(lock)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	old := savedGame(t, t.TempDir())
	old.key(platform.KeyEnter)
	old.walk(90)
	first := old.hotState()
	old.walk(40)
	old.key(platform.KeyEscape)
	old.row("menu.settings")
	last := old.hotState()
	g, to := rebuilt(t, lock, func() hotState { return first }, func() hotState { return last })

	if g.menu.Screen() != menu.Settings || !g.inGame || !g.sim.Paused() {
		t.Fatalf("screen %d, in game %v, paused %v", g.menu.Screen(), g.inGame, g.sim.Paused())
	}
	// The menu of the new one has had a tick, and the state does not change in it.
	if g.sim.Tick() > old.sim.Tick()+2 || g.sim.Hash() != old.sim.Hash() {
		t.Fatalf("tick %d hash %x, want %d %x", g.sim.Tick(), g.sim.Hash(), old.sim.Tick(), old.sim.Hash())
	}
	h := &g.dev.hot
	h.update(g.client)
	to.wait(t, hot.Ready)
	if h.lock != nil || g.err != nil {
		t.Fatalf("lock %v, err %v while the old game runs", h.lock, g.err)
	}
	held.Close()
	h.update(g.client)
	if h.lock == nil {
		t.Fatal("the lock is free and not taken")
	}

	// Back through the menus, and on with the game.
	g.key(platform.KeyEscape)
	g.expect(menu.Paused, "menu.settings", g.host.Panel.Count)
	g.key(platform.KeyEscape)
	place := g.sim.Position()
	g.walk(30)
	if g.menu.Screen() != menu.Play || g.sim.Position() == place {
		t.Fatalf("screen %d, at %v", g.menu.Screen(), g.sim.Position())
	}

	// It gives its state to the one after it.
	if err := json.NewEncoder(to.conn).Encode(hot.Message{Do: hot.Save}); err != nil {
		t.Fatal(err)
	}
	var s hotState
	for deadline := time.Now().Add(5 * time.Second); len(to.got) == 0; {
		if time.Now().After(deadline) {
			t.Fatal("no state")
		}
		h.update(g.client)
		time.Sleep(time.Millisecond)
	}
	if err := json.Unmarshal(to.wait(t, hot.State).State, &s); err != nil || !s.Playing || s.Screen != menu.Play || len(s.Game) == 0 {
		t.Fatalf("%v: playing %v, screen %d, %d bytes", err, s.Playing, s.Screen, len(s.Game))
	}
}

func TestHotRebuildStates(t *testing.T) {
	played := func(t *testing.T, ticks int) hotState {
		g := savedGame(t, t.TempDir())
		g.key(platform.KeyEnter)
		g.walk(ticks)
		return g.hotState()
	}
	always := func(s hotState) func() hotState { return func() hotState { return s } }
	lock := func(t *testing.T) string { return filepath.Join(t.TempDir(), "lock") }

	t.Run("question", func(t *testing.T) {
		s := played(t, 20)
		s.Screen = menu.Confirm
		if g, _ := rebuilt(t, lock(t), always(s)); g.menu.Screen() != menu.Paused || !g.inGame {
			t.Fatalf("screen %d, in game %v", g.menu.Screen(), g.inGame)
		}
	})
	t.Run("menu", func(t *testing.T) {
		g, _ := rebuilt(t, lock(t), always(hotState{Screen: menu.Video}))
		if g.menu.Screen() != menu.Video || g.inGame {
			t.Fatalf("screen %d, in game %v", g.menu.Screen(), g.inGame)
		}
	})
	t.Run("a game begins while it loads", func(t *testing.T) {
		s := played(t, 20)
		g, _ := rebuilt(t, lock(t), always(hotState{}), always(s))
		if g.menu.Screen() != menu.Play || g.sim.Tick() == 0 {
			t.Fatalf("screen %d, tick %d", g.menu.Screen(), g.sim.Tick())
		}
	})
	t.Run("another game while it loads", func(t *testing.T) {
		s := played(t, 20)
		g, _ := rebuilt(t, lock(t), always(played(t, 60)), always(s))
		if g.sim.Tick() > 30 {
			t.Fatalf("tick %d is of the game before", g.sim.Tick())
		}
	})
	t.Run("a damaged game", func(t *testing.T) {
		s := played(t, 20)
		s.Game[len(s.Game)-1]++
		g, _ := rebuilt(t, lock(t), always(s))
		g.step()
		if g.inGame || g.sim.Tick() != 0 || g.menu.Screen() != menu.Notice {
			t.Fatalf("in game %v, tick %d, screen %d", g.inGame, g.sim.Tick(), g.menu.Screen())
		}
	})
	t.Run("the first start", func(t *testing.T) {
		path := lock(t)
		f, err := lockInstance(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := (&development{}).takeLock(path); err == nil {
			t.Fatal("two games run")
		}
	})
}
