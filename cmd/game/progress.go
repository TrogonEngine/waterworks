package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/game/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

const progressSchema = 1

var errProgressFormat = errors.New("unsupported progress format")

// The checksum covers the generation as well as the campaign. This prevents
// damage to a sequence number from turning a stale file into the newest one.
type campaignRecord struct {
	Schema     int              `json:"schema_version"`
	Generation uint64           `json:"generation"`
	Game       session.Progress `json:"game"`
}

type saveFile struct {
	campaignRecord
	SHA256 string `json:"sha256"`
}

func encodeProgress(r campaignRecord) ([]byte, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return json.Marshal(saveFile{r, fmt.Sprintf("%x", sha256.Sum256(body))})
}

func readProgress(path string) (campaignRecord, error) {
	var empty campaignRecord
	f, err := os.Open(path)
	if err != nil {
		return empty, err
	}
	defer f.Close()
	const limit = 16 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return empty, err
	}
	if len(data) > limit {
		return empty, fmt.Errorf("%w: oversized file", errProgressFormat)
	}
	// Check the schema independently. A newer save may also change the
	// type of an existing field. Never replace it with an older backup.
	var header struct {
		Schema json.RawMessage `json:"schema_version"`
	}
	if err = json.Unmarshal(data, &header); err != nil {
		return empty, err
	}
	if header.Schema != nil && string(header.Schema) != strconv.Itoa(progressSchema) {
		return empty, errProgressFormat
	}
	var file saveFile
	if err = json.Unmarshal(data, &file); err != nil {
		return empty, err
	}
	expected, err := encodeProgress(file.campaignRecord)
	if err != nil {
		return empty, err
	}
	if file.Schema != progressSchema || file.Generation == 0 || !bytes.Equal(expected, data) {
		return empty, errors.New("damaged save")
	}
	return file.campaignRecord, nil
}

type campaignFiles struct {
	dir  string
	last campaignRecord
	// Called after the temporary file is synced and before publication.
	beforeRename func() error
}

func (f *campaignFiles) path(index uint64) string {
	return filepath.Join(f.dir, fmt.Sprintf("campaign-%d.json", index%2))
}

func (f *campaignFiles) load(s *session.Session) (recovered bool, err error) {
	var damaged error
	for i := range uint64(2) {
		r, e := readProgress(f.path(i))
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		var ioErr *os.PathError
		if errors.Is(e, errProgressFormat) || errors.As(e, &ioErr) {
			return false, e
		}
		if e == nil && r.Generation%2 != i {
			e = errors.New("invalid save slot")
		}
		if e == nil {
			e = s.CheckProgress(r.Game)
		}
		if e != nil {
			damaged = e
			continue
		}
		if r.Generation > f.last.Generation {
			f.last = r
		}
	}
	if f.last.Generation == 0 {
		return false, damaged
	}
	return damaged != nil, nil
}

func (f *campaignFiles) save(game session.Progress) error {
	next := campaignRecord{Schema: progressSchema, Generation: f.last.Generation + 1, Game: game}
	if next.Generation == 0 {
		return errors.New("save generation exhausted")
	}
	data, err := encodeProgress(next)
	if err != nil {
		return err
	}
	if err := core.WriteFileAtomicChecked(f.path(next.Generation), data, f.beforeRename); err != nil {
		return err
	}
	f.last = next
	return nil
}

// A single writer drains the latest complete snapshot on exit. The window
// thread owns current and saved. Only immutable value copies cross threads.
type autosave struct {
	lock           *core.InstanceLock
	saved, current session.Progress
	pending        chan session.Progress
	failed         chan struct{}
	tasks          *core.TaskGroup
	dirty          bool
	stopped        bool
}

func openAutosave(dir string, s *session.Session) (*autosave, bool, error) {
	lock, err := core.LockInstance(dir)
	if err != nil {
		return nil, false, err
	}
	files := campaignFiles{dir: dir}
	recovered, err := files.load(s)
	if err != nil {
		return nil, false, errors.Join(err, lock.Unlock())
	}
	a, err := files.startWriter(lock)
	return a, recovered, err
}

func (files *campaignFiles) startWriter(lock *core.InstanceLock) (*autosave, error) {
	a := &autosave{lock: lock, saved: files.last.Game, pending: make(chan session.Progress, 1), failed: make(chan struct{})}
	a.tasks = core.NewTaskGroup(context.Background(), "waterworks.campaign", func(*core.TaskError) { close(a.failed) })
	if err := a.tasks.Go("write", func(context.Context) error {
		for game := range a.pending {
			if err := files.save(game); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, errors.Join(err, a.tasks.Shutdown(0), lock.Unlock())
	}
	return a, nil
}

func (a *autosave) close() error {
	if a.stopped {
		return nil
	}
	a.flush()
	a.stopped = true
	close(a.pending)
	// Keep the instance lock until the last atomic write has completed.
	return errors.Join(a.tasks.Shutdown(0), a.lock.Unlock())
}

func (c *client) openCampaign(dir string, log *slog.Logger) {
	a, recovered, err := openAutosave(dir, c.sim)
	if err != nil {
		log.Warn("campaign saves disabled", "error", err)
		c.saveNotice = "save.unavailable"
		if errors.Is(err, errProgressFormat) {
			c.saveNotice = "save.unsupported"
		}
		return
	}
	c.autosave = a
	c.refreshSaves()
	c.menu.ShowMain()
	if recovered {
		c.saveNotice = "save.recovered"
	}
}

func (c *client) closeCampaign() error {
	if c.autosave == nil {
		return nil
	}
	a := c.autosave
	c.autosave = nil
	return a.close()
}

func (c *client) startCampaign() error {
	a := c.autosave
	if err := c.sim.Continue(a.saved); err != nil {
		return err
	}
	a.current = a.saved
	return nil
}

// Keep Continue available in memory if the volume becomes unwritable.
// Poll in menus as well, where no simulation tick will schedule a save.
func (c *client) pollAutosave() {
	a := c.autosave
	if a == nil || a.stopped {
		return
	}
	select {
	case <-a.failed:
		slog.Warn("autosave stopped", "error", a.close())
		c.saveNotice = "save.unavailable"
	default:
		a.flush()
	}
}

func (c *client) saveChanges() {
	if a := c.autosave; a != nil {
		a.capture(c.sim.Progress())
		if a.saved != (session.Progress{}) {
			c.menu.Saved = menu.GoodSave
		} else {
			c.menu.Saved = menu.NoSave
		}
	}
}

// Coalesce changes while the disk is busy. A fresh game leaves the old
// campaign intact until the player actually earns something.
func (a *autosave) capture(next session.Progress) {
	if next == a.current {
		return
	}
	a.current, a.saved, a.dirty = next, next, true
}

// Only the frame update and shutdown communicate with the writer. Fixed
// simulation ticks record a value on the client without touching channels.
func (a *autosave) flush() {
	if a.stopped || !a.dirty {
		return
	}
	select {
	case <-a.pending:
	default:
	}
	a.pending <- a.saved
	a.dirty = false
}
