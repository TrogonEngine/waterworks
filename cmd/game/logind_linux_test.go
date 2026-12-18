package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/trogonengine/waterworks/cmd/internal/dbus"
	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type inhibitor struct{ what, who, why, mode string }

// listInhibitors calls logind's ListInhibitors, a(ssssuu).
func listInhibitors(t *testing.T) []inhibitor {
	t.Helper()
	c, err := dbus.DialSystem(time.Second)
	if err != nil {
		t.Skipf("no system bus: %v", err)
	}
	defer c.Close()
	m, err := c.Call("org.freedesktop.login1", "/org/freedesktop/login1", "org.freedesktop.login1.Manager", "ListInhibitors")
	if err != nil {
		t.Skipf("no logind: %v", err)
	}
	dbus.CloseFDs(m.FDs)
	d := dbus.Decoder{B: m.Body}
	n := int(d.Uint32())
	d.Pad(8) // array elements are structs
	var out []inhibitor
	for end := d.Pos() + n; d.Pos() < end; d.Pad(8) {
		out = append(out, inhibitor{d.String(), d.String(), d.String(), d.String()})
		d.Uint32() // uid
		d.Uint32() // pid
		if d.Failed() {
			t.Fatal("short reply")
		}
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
