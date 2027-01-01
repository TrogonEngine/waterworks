package save

import (
	"fmt"
	"slices"

	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Journal records every frame a session steps, so the session can be
// saved at any tick boundary. Frames are only appended: a [File] taken
// from it stays valid while the journal grows, so it can be encoded and
// written on another goroutine.
type Journal struct {
	s         *session.Session
	streaming bool
	seed      uint64
	audio     [5]float32
	start     string
	frames    []session.Frame
}

// NewJournal starts journaling s, a fresh session created with seed and
// the preferences p by session.NewStreaming (streaming) or session.New.
func NewJournal(s *session.Session, streaming bool, p settings.Preferences) (*Journal, error) {
	if s.Tick() != 0 {
		return nil, fmt.Errorf("save: journaling needs a fresh session, at tick %d", s.Tick())
	}
	return &Journal{s: s, streaming: streaming, seed: s.Seed(), audio: [5]float32{p.Master, p.Music, p.SFX, p.Voice, p.UI}}, nil
}

// Start places the Keeper at a named start position before the first
// tick, as test routes do, and records it.
func (j *Journal) Start(name string) error {
	if err := j.s.PlaceKeeper(name); err != nil {
		return err
	}
	j.start = name
	return nil
}

// Session returns the journaled session.
func (j *Journal) Session() *session.Session { return j.s }

// Complete reports whether the session stands at a tick boundary the
// journal has recorded, the only state [Journal.Save] can capture.
func (j *Journal) Complete() bool { return j.s.Tick() == uint64(len(j.frames)) }

// Step steps the session and records f. Frames must follow each other
// tick by tick, as the client and the autopilot produce them.
func (j *Journal) Step(f session.Frame) error {
	if f.Tick != j.s.Tick()+1 {
		return fmt.Errorf("save: frame for tick %d after tick %d", f.Tick, j.s.Tick())
	}
	if err := j.s.Step(f); err != nil {
		return err
	}
	j.frames = append(j.frames, f)
	return nil
}

// Recorded appends f after another stepper (a replay recorder, a bench)
// stepped the session with it.
func (j *Journal) Recorded(f session.Frame) error {
	if f.Tick != j.s.Tick() || f.Tick != uint64(len(j.frames))+1 {
		return fmt.Errorf("save: recorded frame for tick %d at tick %d", f.Tick, j.s.Tick())
	}
	j.frames = append(j.frames, f)
	return nil
}

// Save captures the session now, at a tick boundary. label names the
// build in messages about the file.
func (j *Journal) Save(label string) *File {
	return &File{
		Version: FormatVersion, Streaming: j.streaming, Seed: j.seed,
		Tick: j.s.Tick(), Hash: j.s.Hash(), Audio: j.audio, Label: label, Start: j.start,
		Frames: j.frames[:len(j.frames):len(j.frames)],
	}
}

// RestoreOptions are the host's hooks into a restore, which can take
// seconds and run off the frame goroutine.
type RestoreOptions struct {
	// Prepare runs on the fresh session before its first tick.
	Prepare func(*session.Session) error
	// Progress runs about every ten seconds of play, with the fraction
	// done. An error cancels the restore.
	Progress func(float32) error
	// Changed is for a build with other rules than the one that saved, while
	// somebody works on them. The same actions then lead to another state, and
	// that is no error. It is one if the session refuses an action.
	Changed bool
}

// Restore replays f into a fresh session and returns it with its journal,
// ready to play on. A room load recorded in the journal is prepared and
// staged at its activation tick, as the live game stages it from its
// worker, so a save taken while a room was loading restores with the
// same load pending. The state hash must match the file's, or the error
// wraps [ErrDiverged].
func Restore(f *File, opts ...RestoreOptions) (*Journal, error) {
	var o RestoreOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	create := session.New
	if f.Streaming {
		create = session.NewStreaming
	}
	p := f.Gains()
	s, err := create(f.Seed, p)
	if err != nil {
		return nil, err
	}
	j, err := NewJournal(s, f.Streaming, p)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	fail := func(err error) (*Journal, error) {
		_ = s.Close()
		return nil, err
	}
	if o.Prepare != nil {
		if err := o.Prepare(s); err != nil {
			return fail(err)
		}
	}
	if f.Start != "" {
		if err := j.Start(f.Start); err != nil {
			return fail(fmt.Errorf("%w: %w", ErrDiverged, err))
		}
	}
	if err := j.replay(f, o); err != nil {
		return fail(err)
	}
	return j, nil
}

// Extend plays on to the state of f, which is a later save of the same game.
// It reports false, and changes nothing, if the game of f went another way,
// such as after a new start. After an error the session is of no use.
func (j *Journal) Extend(f *File, opts ...RestoreOptions) (bool, error) {
	n := len(j.frames)
	if !j.Complete() || len(f.Frames) < n || f.Seed != j.seed || f.Streaming != j.streaming || f.Audio != j.audio || f.Start != j.start ||
		!slices.Equal(f.Frames[:n], j.frames) {
		return false, nil
	}
	var o RestoreOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	return true, j.replay(f, o)
}

// replay steps the frames of f that the session has not had.
func (j *Journal) replay(f *File, o RestoreOptions) error {
	s := j.s
	for i := len(j.frames); i < len(f.Frames); i++ {
		fr := f.Frames[i]
		if o.Progress != nil && i%600 == 0 {
			if err := o.Progress(float32(i) / float32(len(f.Frames))); err != nil {
				return err
			}
		}
		if fr.Command == session.ActivateSluice {
			if req, ok := s.PendingRoom(); ok {
				room, err := req.Prepare()
				if err != nil {
					return err
				}
				if err := s.StageRoom(room); err != nil {
					return err
				}
			}
		}
		if err := j.Step(fr); err != nil {
			return fmt.Errorf("%w: tick %d: %w", ErrDiverged, fr.Tick, err)
		}
	}
	if !o.Changed && (s.Tick() != f.Tick || s.Hash() != f.Hash) {
		return fmt.Errorf("%w: tick %d hash %016x, saved %016x by %q", ErrDiverged, s.Tick(), s.Hash(), f.Hash, f.Label)
	}
	return nil
}
