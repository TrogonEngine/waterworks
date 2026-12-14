package save

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ErrNoSave reports a slot with no loadable save: none written, or both
// generations damaged. No file is deleted either way (§15.19).
var ErrNoSave = errors.New("save: no loadable save")

// Slot is one save slot in a directory: the current file "<name>.sav"
// and the previous generation "<name>.prev.sav", kept for a corrupt-file
// fallback (§14: one manual slot and one autosave slot, each keeping the
// previous generation).
type Slot struct {
	Dir, Name string
}

// Current and Previous return the slot's two file paths.
func (s Slot) Current() string  { return filepath.Join(s.Dir, s.Name+".sav") }
func (s Slot) Previous() string { return filepath.Join(s.Dir, s.Name+".prev.sav") }

func (s Slot) tmpPrefix() string { return "." + s.Name + ".tmp-" }

// Write stores data as the slot's current save atomically (§15.15): the
// bytes go to a temporary file in the same directory, which is synced and
// closed; a current save that loads becomes the previous generation; the
// temporary file is renamed over the current one and the directory is
// synced. A process killed at any point leaves the old save or the new
// one loadable, never a torn one: [Slot.Load] falls back to the previous
// generation when the current file is missing or damaged.
//
// A current save from a newer build is never overwritten: Write returns
// an error wrapping [ErrNewer] and changes nothing.
func (s Slot) Write(data []byte) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	cur, err := os.ReadFile(s.Current())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if v, ok := PeekVersion(cur); ok && v > FormatVersion {
		return fmt.Errorf("%w: %s is format %d; not overwriting it", ErrNewer, s.Current(), v)
	}
	s.removeTemporaries()
	f, err := os.CreateTemp(s.Dir, s.tmpPrefix()+"*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if cur != nil {
		if _, derr := Decode(cur, DefaultLimits()); derr == nil {
			if err := rename(s.Current(), s.Previous()); err != nil {
				_ = os.Remove(tmp)
				return err
			}
		}
	}
	if err := rename(tmp, s.Current()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if runtime.GOOS != "windows" {
		if d, err := os.Open(s.Dir); err == nil {
			_ = d.Sync()
			_ = d.Close()
		}
	}
	return nil
}

// rename retries briefly: on Windows an antivirus or indexer can hold the
// target for a moment (§15.15).
func rename(from, to string) error {
	var err error
	for attempt := range 5 {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(time.Duration(10<<attempt) * time.Millisecond)
	}
	return err
}

// removeTemporaries deletes temporary files left by a killed writer. Only
// one instance runs at a time, so none is in use.
func (s Slot) removeTemporaries() {
	ents, err := os.ReadDir(s.Dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), s.tmpPrefix()) {
			_ = os.Remove(filepath.Join(s.Dir, e.Name()))
		}
	}
}

// Loaded is the result of [Slot.Load].
type Loaded struct {
	File *File
	// Previous is true when the current save was missing or damaged and
	// the previous generation loaded instead: show the player a notice.
	Previous bool
	// Problem describes why the current save did not load, if it did not.
	Problem error
}

// Load reads the slot's newest loadable save. A current save from a newer
// build is refused with [ErrNewer], without falling back: an older build
// must not continue from older progress and then overwrite the newer
// save. With neither generation loadable it returns [ErrNoSave]; it
// never deletes or rewrites a file.
func (s Slot) Load(lim Limits) (Loaded, error) {
	read := func(p string) (*File, error) {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		return Decode(b, lim)
	}
	f, err := read(s.Current())
	if err == nil {
		return Loaded{File: f}, nil
	}
	if errors.Is(err, ErrNewer) {
		return Loaded{}, err
	}
	prev, perr := read(s.Previous())
	if perr == nil {
		return Loaded{File: prev, Previous: true, Problem: err}, nil
	}
	if errors.Is(perr, ErrNewer) {
		return Loaded{}, perr
	}
	if errors.Is(err, fs.ErrNotExist) && errors.Is(perr, fs.ErrNotExist) {
		return Loaded{}, ErrNoSave
	}
	return Loaded{Problem: err}, fmt.Errorf("%w: current: %v; previous: %v", ErrNoSave, err, perr)
}
