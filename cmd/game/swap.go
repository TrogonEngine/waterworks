package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync/atomic"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/sound"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// gameLoad prepares another session off the frame goroutine, behind the
// loading screen: Continue replays a save, and a new game after play needs
// fresh rooms. The game in progress stays whole until the swap.
type gameLoad struct {
	progress atomic.Uint32 // float32 bits
	prepare  func(*gameLoad) (*save.Journal, error)
	done     chan loadedGame // nil until pollLoad starts it
	entered  func()          // called before the first tick, may be nil
	previous bool            // the newest save was damaged
	swapping bool
}

type loadedGame struct {
	journal *save.Journal
	err     error
}

// refreshSaves reads the slot for the main menu.
func (c *client) refreshSaves() {
	c.menu.Saved, c.saved = menu.NoSave, save.Loaded{}
	if c.saves == nil {
		if c.autosave != nil && c.autosave.saved != (session.Progress{}) {
			c.menu.Saved = menu.GoodSave
		}
		return
	}
	l, err := c.saves.slot.Load(save.DefaultLimits())
	switch {
	case err == nil:
		c.menu.Saved, c.saved = menu.GoodSave, l
	case errors.Is(err, save.ErrNewer):
		c.menu.Saved = menu.NewerSave
	case l.Problem != nil:
		c.menu.Saved = menu.DamagedSave
		c.saves.log.Warn("no save could be loaded", "err", err)
	}
}

// prepareSession connects a session to the window driver and the script
// watchdog before its first tick.
func (c *client) prepareSession(s *session.Session) error {
	if c.monitor != nil {
		if err := s.ObserveScripts(c.monitor); err != nil {
			return err
		}
	}
	return s.UseWindowDriver()
}

// start begins a new game, in the prepared session when nothing was
// played in it.
func (c *client) start() {
	if !c.inGame {
		c.inGame = true
		c.menu.ShowPlay()
		return
	}
	prefs, seed := c.prefs, c.dev.seed()
	c.load(&gameLoad{}, func(*gameLoad) (*save.Journal, error) {
		s, err := session.NewStreaming(seed, prefs)
		if err != nil {
			return nil, err
		}
		err = c.prepareSession(s)
		var j *save.Journal
		if err == nil {
			j, err = save.NewJournal(s, true, prefs)
		}
		if err != nil {
			return nil, errors.Join(err, s.Close())
		}
		return j, nil
	})
}

// resume continues the game still in memory, or loads the newest save.
func (c *client) resume() {
	if c.inGame {
		c.enter()
		return
	}
	file := c.saved.File
	if file == nil {
		return
	}
	c.load(&gameLoad{previous: c.saved.Previous}, func(l *gameLoad) (*save.Journal, error) {
		return save.Restore(file, save.RestoreOptions{Prepare: c.prepareSession, Progress: func(v float32) error {
			l.progress.Store(math.Float32bits(v))
			return c.swaps.Context().Err()
		}})
	})
}

// load asks for a load. The fixed tick calls it and pollLoad starts it.
func (c *client) load(l *gameLoad, prepare func(*gameLoad) (*save.Journal, error)) {
	l.prepare, c.incoming = prepare, l
}

func (c *client) startLoad(l *gameLoad) {
	if c.swaps == nil {
		c.swaps = core.NewTaskGroup(context.Background(), "waterworks.load", nil)
	}
	l.done = make(chan loadedGame, 1)
	if err := c.swaps.Go("load", func(context.Context) error {
		j, err := l.prepare(l)
		l.done <- loadedGame{j, err}
		return nil
	}); err != nil {
		l.done <- loadedGame{err: err}
	}
}

// pollLoad runs in Update. It starts a load and hands a finished load to the frame's safe
// point, the only place a world can be replaced.
func (c *client) pollLoad() {
	l := c.incoming
	if l == nil || l.swapping {
		return
	}
	if l.done == nil {
		c.startLoad(l)
	}
	select {
	case g := <-l.done:
		if g.err != nil {
			c.incoming = nil
			c.loadFailed(g.err)
			return
		}
		l.swapping = true
		if err := c.app.Post(func() {
			c.incoming = nil
			if err := c.swap(g.journal); err != nil {
				c.fail(err)
				return
			}
			c.enter()
			if l.entered != nil {
				l.entered()
			}
			if l.previous {
				c.menu.Warn("previous", "")
			}
		}); err != nil {
			c.fail(errors.Join(err, g.journal.Session().Close()))
		}
	default:
	}
}

// loadFailed keeps the main menu open. The files stay as they are.
func (c *client) loadFailed(err error) {
	if c.saves != nil {
		c.saves.log.Error("load failed", "err", err)
	}
	c.menu.Saved = menu.DamagedSave
	c.menu.ShowMain()
	c.menu.Warn("load", "")
}

// enter opens the screen the session was left on. A line of dialogue
// opens again by itself on the next tick.
func (c *client) enter() {
	c.inGame = true
	switch {
	case c.sim.RoomFailed():
		c.menu.ShowLoadError()
	default:
		c.menu.ShowPlay()
	}
}

// swap replaces the session and everything that presents it.
func (c *client) swap(j *save.Journal) error {
	next := j.Session()
	old := c.sim
	c.sim = next
	if c.saves != nil {
		c.saves.journal = j
	}
	c.loader = roomLoader{group: c.loader.group}
	c.speech, c.caption, c.exit, c.latch = hudCue{}, hudCue{}, hudExit{}, session.Latch{}
	c.previous, c.prevTender = next.Position(), next.TenderPosition()
	err := errors.Join(c.dev.swapped(), old.Close())
	if c.sound != nil && c.output != nil {
		c.sound.Close(next.Tick())
		c.sound = sound.New(c.output.Mixer)
	}
	if c.view == nil {
		return err // no view world in a test without a window
	}
	c.room.Close()
	c.room = roomview.View{}
	err = errors.Join(err, c.app.DestroyWorld(c.view))
	w, werr := c.app.CreateWorld(core.WorldConfig{Name: "view", Mode: core.WorldEdit})
	if werr != nil {
		return errors.Join(err, werr)
	}
	c.view = w
	st, ok := world.StoreOf(w)
	if !ok {
		return errors.Join(err, fmt.Errorf("view world has no store"))
	}
	return errors.Join(err, c.room.BuildSession(st, next))
}
