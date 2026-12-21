//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

// errRunning reports a second copy of the game (§15.19: a lock file in the
// runtime directory; the second launch exits with a message, so saves
// never interleave).
var errRunning = errors.New("The Waterworks is already running")

// lockOffset is where the lock sits: one byte far past the "pid N" text.
// Windows locks are mandatory, so locking the text itself would stop a
// second launch from reading which process holds the lock.
const lockOffset = 1 << 30

// lockInstance takes the game's instance lock at path, a LockFileEx byte
// lock the system drops when the process ends however it ends.
func lockInstance(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	ol := windows.Overlapped{Offset: lockOffset}
	err = windows.LockFileEx(windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ol)
	if err != nil {
		f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
			holder := ""
			if b, rerr := os.ReadFile(path); rerr == nil {
				if pid, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "pid "); ok {
					holder = " (process " + pid + ")"
				}
			}
			return nil, fmt.Errorf("%w%s", errRunning, holder)
		}
		return nil, err
	}
	if err := f.Truncate(0); err == nil {
		_, _ = f.WriteAt([]byte("pid "+strconv.Itoa(os.Getpid())+"\n"), 0)
	}
	return f, nil
}
