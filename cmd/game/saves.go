package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
)

// shutdownSaveWait is how long quitting, a closed window or SIGTERM waits
// for a pending save (§15.6: let a pending save finish within 1 s).
const shutdownSaveWait = time.Second

// saver keeps the game's autosave slot (§14 save model): the session is
// journaled every tick, a save is captured at a tick boundary on the frame
// goroutine and written on its own goroutine, atomically, with a logind
// delay lock held while the file is written.
type saver struct {
	journal *save.Journal
	slot    save.Slot
	label   string
	log     *slog.Logger
	inhibit func(why string) (io.Closer, error)
	// write is save.Slot.Write; tests slow it down.
	write func(save.Slot, []byte) error

	tasks   *core.TaskGroup
	pending *sync.WaitGroup // completion of the last save, owned by the frame goroutine
	mu      sync.Mutex
	err     error
	written int
}

func newSaver(j *save.Journal, dir, label string, log *slog.Logger) *saver {
	return &saver{
		journal: j, slot: save.Slot{Dir: dir, Name: "auto"}, label: label, log: log,
		inhibit: inhibitShutdown, write: save.Slot.Write,
		tasks: core.NewTaskGroup(context.Background(), "waterworks.saves", nil),
	}
}

// recorded journals a frame the session has just stepped.
func (s *saver) recorded(f session.Frame) error { return s.journal.Recorded(f) }

// save captures the session now and writes it in the background.
func (s *saver) save() {
	if s.journal.Session().Tick() == 0 {
		return // nothing played yet
	}
	if !s.journal.Complete() {
		// A panic inside a tick shuts the game down with the tick half
		// done. The last save is worth more than this state.
		s.log.Error("not saved: the last tick did not finish")
		return
	}
	f := s.journal.Save(s.label)
	// Workers can start out of order. Chain the writes while capturing
	// them so a late checkpoint cannot replace a newer save on quit.
	previous, done := s.pending, new(sync.WaitGroup)
	done.Add(1)
	err := s.tasks.Go("save", func(context.Context) error {
		defer done.Done()
		if previous != nil {
			previous.Wait()
		}
		// The write ignores cancellation: a save that has started finishes,
		// so the slot holds the old or the new file (§15.15).
		err := s.store(f)
		s.mu.Lock()
		if err != nil {
			s.err = err
		} else {
			s.written++
		}
		s.mu.Unlock()
		if err != nil {
			s.log.Error("save failed", "err", err)
		}
		return nil
	})
	if err != nil {
		s.log.Error("save not started", "err", err)
		return
	}
	s.pending = done
}

func (s *saver) store(f *save.File) error {
	b, err := save.Encode(f)
	if err != nil {
		return err
	}
	if s.inhibit != nil {
		if lock, err := s.inhibit("Saving the game"); err == nil {
			defer lock.Close()
		} else if !errors.Is(err, errors.ErrUnsupported) {
			s.log.Debug("no logind delay lock", "err", err)
		}
	}
	return s.write(s.slot, b)
}

// wait waits up to d for pending saves, the last thing the saver does,
// and reports whether they finished.
func (s *saver) wait(d time.Duration) bool { return s.tasks.Shutdown(d) == nil }

// Err returns the last failed save's error.
func (s *saver) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}
