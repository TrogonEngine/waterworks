package main

import (
	"encoding/binary"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type inhibitor struct{ what, who, why, mode string }

// listInhibitors calls logind's ListInhibitors, a(ssssuu).
func listInhibitors(t *testing.T) []inhibitor {
	t.Helper()
	c, err := dialSystemBus(time.Second)
	if err != nil {
		t.Skipf("no system bus: %v", err)
	}
	defer c.Close()
	body, fds, err := c.call("org.freedesktop.login1", "/org/freedesktop/login1", "org.freedesktop.login1.Manager", "ListInhibitors", "", nil)
	closeFDs(fds)
	if err != nil {
		t.Skipf("no logind: %v", err)
	}
	if len(body) < 4 {
		t.Fatal("short reply")
	}
	n := int(binary.LittleEndian.Uint32(body))
	pos := 8 // array length, then padding to the struct alignment
	end := pos + n
	str := func() (string, error) {
		pos = (pos + 3) &^ 3
		if pos+4 > len(body) {
			return "", errors.New("short")
		}
		l := int(binary.LittleEndian.Uint32(body[pos:]))
		if pos+4+l+1 > len(body) {
			return "", errors.New("short")
		}
		s := string(body[pos+4 : pos+4+l])
		pos += 4 + l + 1
		return s, nil
	}
	var out []inhibitor
	for pos < end {
		pos = (pos + 7) &^ 7
		var f [4]string
		for i := range f {
			s, err := str()
			if err != nil {
				t.Fatal(err)
			}
			f[i] = s
		}
		pos = (pos+3)&^3 + 8 // uid, pid
		out = append(out, inhibitor{f[0], f[1], f[2], f[3]})
	}
	return out
}

func holding(list []inhibitor) bool {
	for _, i := range list {
		if i.who == inhibitWho && i.mode == "delay" && i.why == "Saving the game" {
			return true
		}
	}
	return false
}

// TestSaveHoldsDelayLock: while a save is written the game holds a logind
// shutdown and sleep delay lock, and releases it when the write ends
// (§15.6). Skipped where there is no system bus or logind.
func TestSaveHoldsDelayLock(t *testing.T) {
	before := listInhibitors(t)
	if holding(before) {
		t.Skip("another copy of the game holds a lock")
	}
	lock, err := inhibitShutdown("Saving the game")
	if err != nil {
		t.Skipf("logind refused the delay lock: %v", err)
	}
	during := listInhibitors(t)
	if !holding(during) {
		t.Fatalf("no delay lock while saving: %+v", during)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	released := func() {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for holding(listInhibitors(t)) {
			if time.Now().After(deadline) {
				t.Fatal("the delay lock outlived the save")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	released()

	// The saver takes it around its own write.
	s, err := session.NewStreaming(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	j, err := save.NewJournal(s, true, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Step(session.Frame{Tick: 1, Forward: 1}); err != nil {
		t.Fatal(err)
	}
	sv := newSaver(j, t.TempDir(), "test", slog.New(slog.DiscardHandler))
	started := make(chan struct{}, 1)
	sv.write = slowWrite(300*time.Millisecond, started)
	sv.save()
	<-started
	if !holding(listInhibitors(t)) {
		t.Error("the saver wrote without a delay lock")
	}
	if !sv.wait(time.Second) || sv.Err() != nil {
		t.Fatal(sv.Err())
	}
	released()
}
