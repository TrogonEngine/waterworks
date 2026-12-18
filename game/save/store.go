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

// Storage keeps whole named files. The desktop game uses [Dir]; the browser
// build has no files and keeps them in the page's own database.
type Storage interface {
	// Read returns a file's bytes, or an error wrapping [fs.ErrNotExist].
	Read(name string) ([]byte, error)
	// Replace stores data as name, whole or not at all: a reader, or the
	// next run after a kill, finds the old file or the new one. A present
	// file takes the name keep first, unless keep is empty.
	Replace(name, keep string, data []byte) error
}

// Slot is one save slot in a storage: the current file "<name>.sav" and
// the previous generation "<name>.prev.sav", kept for a corrupt-file
// fallback (§14: one manual slot and one autosave slot, each keeping the
// previous generation). Without a Store the files are in the directory Dir.
type Slot struct {
	Dir, Name string
	Store     Storage
}

// Current and Previous return the slot's two file paths.
func (s Slot) Current() string  { return filepath.Join(s.Dir, s.current()) }
func (s Slot) Previous() string { return filepath.Join(s.Dir, s.previous()) }

func (s Slot) current() string  { return s.Name + ".sav" }
func (s Slot) previous() string { return s.Name + ".prev.sav" }

func (s Slot) storage() Storage {
	if s.Store != nil {
		return s.Store
	}
	return Dir(s.Dir)
}

// Write stores data as the slot's current save atomically (§15.15). A
// current save that loads becomes the previous generation; a damaged one
// is replaced, and the previous generation stays. A process killed at any
// point leaves the old save or the new one loadable, never a torn one:
// [Slot.Load] falls back to the previous generation when the current file
// is missing or damaged.
//
// A current save from a newer build is never overwritten: Write returns
// an error wrapping [ErrNewer] and changes nothing.
func (s Slot) Write(data []byte) error {
	st := s.storage()
	cur, err := st.Read(s.current())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if v, ok := PeekVersion(cur); ok && v > FormatVersion {
		return fmt.Errorf("%w: %s is format %d; not overwriting it", ErrNewer, s.Current(), v)
	}
	keep := ""
	if cur != nil {
		if _, derr := Decode(cur, DefaultLimits()); derr == nil {
			keep = s.previous()
		}
	}
	return st.Replace(s.current(), keep, data)
}

// Dir is a directory of files.
type Dir string

// Read implements [Storage].
func (d Dir) Read(name string) ([]byte, error) { return os.ReadFile(filepath.Join(string(d), name)) }

// Replace implements [Storage]: the bytes go to a temporary file in the
// same directory, which is synced and closed, then renamed over the old
// one, and the directory is synced.
func (d Dir) Replace(name, keep string, data []byte) error {
	dir, path := string(d), filepath.Join(string(d), name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	prefix := "." + strings.TrimSuffix(name, filepath.Ext(name)) + ".tmp-"
	d.removeTemporaries(prefix)
	f, err := os.CreateTemp(dir, prefix+"*")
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
	if keep != "" {
		if err := rename(path, filepath.Join(dir, keep)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if runtime.GOOS != "windows" {
		if d, err := os.Open(dir); err == nil {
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
func (d Dir) removeTemporaries(prefix string) {
	ents, err := os.ReadDir(string(d))
	if err != nil {
		return
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), prefix) {
			_ = os.Remove(filepath.Join(string(d), e.Name()))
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
	st := s.storage()
	read := func(name string) (*File, error) {
		b, err := st.Read(name)
		if err != nil {
			return nil, err
		}
		return Decode(b, lim)
	}
	f, err := read(s.current())
	if err == nil {
		return Loaded{File: f}, nil
	}
	if errors.Is(err, ErrNewer) {
		return Loaded{}, err
	}
	prev, perr := read(s.previous())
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
