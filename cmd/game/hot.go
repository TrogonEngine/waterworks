//go:build dev

package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/render/window"
	"github.com/trogonengine/ui/hot"
	"github.com/trogonengine/waterworks/game/save"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// lockWait is how long the game waits for the lock of the one before, which
// saves and ends in that time.
const lockWait = 5 * time.Second

// hotGame lets a new build of the game take over from the old one, under
// "uiscreen run". The new one replays the old one's actions behind its
// loading screen, while the old one still plays.
type hotGame struct {
	program *hot.Program
	first   *hotState // of the game before, nil if there was none

	ready  chan struct{} // closed when only the replay is left
	last   hotState      // what the replay went to, once it is done
	failed bool          // the new code cannot replay it
	back   bool          // the player is where the old game was
	images uint64        // the window's, at that moment

	path  string // of the lock that the old game still has
	since time.Time
	lock  *os.File
}

// hotState is what a build gives to the next one.
type hotState struct {
	Game    []byte // a save, nil if nothing was played
	Playing bool
	Screen  menu.Screen
	Width   int // of the window
	Height  int
}

// takeLock takes the lock of the only running game. The game before may have
// it until this one has taken over.
func (d *development) takeLock(path string) (*os.File, error) {
	h := &d.hot
	if !d.scripted() {
		h.program = hot.Start()
	}
	var s hotState
	if h.program.Load(&s) {
		h.first = &s
	}
	f, err := lockInstance(path)
	if errors.Is(err, errRunning) && h.first != nil {
		h.path = path
		return nil, nil
	}
	return f, err
}

// window gives the window the size of the one before, and leaves the keyboard
// to the editor of who made the change.
func (h *hotGame) window(w *window.Config) {
	w.NoFocus = h.first != nil
	if h.first != nil && h.first.Width > 0 && h.first.Height > 0 {
		w.Width, w.Height = h.first.Width, h.first.Height
	}
}

func (h *hotGame) install(app *core.App, c *client) error {
	if h.program == nil {
		return nil
	}
	h.start(c)
	h.program.Serve(hot.Options{Save: func() any { return c.hotState() }, Quit: app.RequestQuit})
	return app.AddSystem(core.Update, core.System{Name: "hot.frame", After: []string{"client.menu"}, Run: func(*core.SystemCtx) { h.update(c) }})
}

// start replays what was played, if there is anything.
func (h *hotGame) start(c *client) {
	h.ready = make(chan struct{})
	if h.first == nil {
		h.back = true
		return
	}
	if len(h.first.Game) == 0 {
		return // update does the rest
	}
	c.load(&gameLoad{entered: func() { h.arrive(c) }}, func(l *gameLoad) (j *save.Journal, err error) {
		defer func() {
			if err != nil {
				h.failed = true // the main menu says so
			}
		}()
		j, err = h.replay(c, l, h.first)
		if err != nil {
			return nil, err
		}
		select {
		case <-h.ready:
		case <-c.swaps.Context().Done():
			return nil, errors.Join(c.swaps.Context().Err(), j.Session().Close())
		}
		// The old game went on in the meantime.
		for {
			if !h.program.Load(&h.last) || len(h.last.Game) == 0 {
				h.last = *h.first
				return j, nil
			}
			f, err := save.Decode(h.last.Game, save.DefaultLimits())
			if err != nil {
				return nil, errors.Join(err, j.Session().Close())
			}
			ok, err := j.Extend(f, save.RestoreOptions{Changed: true})
			if err != nil {
				return nil, errors.Join(err, j.Session().Close())
			}
			if ok {
				return j, nil
			}
			// It is another game now.
			if err := j.Session().Close(); err != nil {
				return nil, err
			}
			if j, err = h.replay(c, l, &h.last); err != nil {
				return nil, err
			}
		}
	})
}

// arrive puts the player where the old game was.
func (h *hotGame) arrive(c *client) {
	h.back = true
	if !h.failed {
		c.showHot(h.last)
	}
	h.images = c.window.Stats().Images
}

// replay leads to what the new code makes of the actions. That can be another
// place than before, if it changes the rules.
func (h *hotGame) replay(c *client, l *gameLoad, s *hotState) (*save.Journal, error) {
	f, err := save.Decode(s.Game, save.DefaultLimits())
	if err != nil {
		return nil, err
	}
	return save.Restore(f, save.RestoreOptions{Changed: true, Prepare: c.prepareSession, Progress: func(v float32) error {
		l.progress.Store(math.Float32bits(v))
		return c.swaps.Context().Err()
	}})
}

// update runs in each frame.
func (h *hotGame) update(c *client) {
	if c.loading != nil || c.err != nil {
		return
	}
	if !h.back {
		if len(h.first.Game) == 0 {
			// Only a menu was open. A game can have begun since.
			h.program.Load(h.first)
			h.last = *h.first
			if len(h.last.Game) > 0 {
				h.start(c)
				return
			}
		}
		select {
		case <-h.ready:
		default:
			close(h.ready)
		}
		if c.incoming != nil {
			return
		}
		h.arrive(c)
		return
	}
	// The old window goes when this one shows the game.
	if h.first != nil && c.view != nil && c.window.Stats().Images < h.images+2 {
		return
	}
	h.program.Frame()
	if err := h.waitLock(); err != nil {
		c.fail(err)
	}
}

// waitLock takes the lock when the old game has ended.
func (h *hotGame) waitLock() error {
	if h.path == "" {
		return nil
	}
	if h.since.IsZero() {
		h.since = time.Now()
	}
	f, err := lockInstance(h.path)
	switch {
	case err == nil:
		h.lock, h.path = f, ""
	case !errors.Is(err, errRunning) || time.Since(h.since) > lockWait:
		return fmt.Errorf("after a rebuild: %w", err)
	}
	return nil
}

func (h *hotGame) close() error {
	if h.lock == nil {
		return nil
	}
	return h.lock.Close()
}

// hotState is called between two frames.
func (c *client) hotState() hotState {
	s := hotState{Playing: c.inGame, Screen: c.menu.Screen()}
	if !c.window.Fullscreen() {
		s.Width, s.Height = c.window.Size()
	}
	if j := c.saves.journal; j.Session().Tick() > 0 && j.Complete() {
		b, err := save.Encode(j.Save(c.saves.label))
		if err != nil {
			c.saves.log.Error("the game cannot go on after a rebuild", "err", err)
			return s
		}
		s.Game = b
	}
	return s
}

// showHot opens the menu that the old game was in. The notices of the start
// were in that one too.
func (c *client) showHot(s hotState) {
	c.menu.DropNotices()
	c.inGame = s.Playing
	switch s.Screen {
	case menu.Play, menu.Dialogue, menu.Book, menu.LoadError:
		c.enter() // the session opens the others again
	default:
		c.menu.Return(s.Screen, s.Playing)
	}
}
