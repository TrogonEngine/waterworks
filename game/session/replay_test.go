//go:build dev

package session_test

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func verify(t *testing.T, p settings.Preferences, frames ...session.Frame) (*session.Session, []byte) {
	t.Helper()
	var data bytes.Buffer
	s := start(t, p)
	r, err := s.Record(&data)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frames {
		if err := r.Step(f); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := session.Replay(bytes.NewReader(data.Bytes()))
	if err != nil || result.Hash != s.Hash() || result.Ticks != s.Tick() {
		t.Fatalf("%+v %v", result, err)
	}
	return s, data.Bytes()
}

func TestRecordingUsesFinalStart(t *testing.T) {
	for _, name := range []string{"yard-crank", "gate", "depot-door"} {
		s := start(t, settings.Defaults("en"))
		var data bytes.Buffer
		r, err := s.Record(&data)
		if err != nil {
			t.Fatal(err)
		}
		for _, at := range []string{"yard-crank", name} {
			if err := s.PlaceKeeper(at); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		if got, err := session.Replay(&data); err != nil || got.Hash != s.Hash() {
			t.Errorf("%s at tick zero: %+v, %v", name, got, err)
		}
	}
}

func TestReplayWithMenus(t *testing.T) {
	p := settings.Defaults("en")
	p.Music = .6
	s, _ := verify(t, p, session.Frame{Tick: 1, Forward: 1}, session.Frame{Tick: 2, Command: session.Pause}, session.Frame{Tick: 3, Command: session.Music, Value: .25}, session.Frame{Tick: 4, Forward: 1}, session.Frame{Tick: 5, Command: session.Resume}, session.Frame{Tick: 6, Forward: 1})
	if s.Paused() || s.Position()[2] < 3.146 || s.Position()[2] > 3.147 {
		t.Fatal(s.Position())
	}
}

func bindings(t *testing.T) *core.ActionMap {
	a := core.NewApp()
	if err := input.Install(a); err != nil {
		t.Fatal(err)
	}
	return a.MustResource[*core.ActionMap]()
}

func TestReplayCarriesInputSettings(t *testing.T) {
	p := settings.Defaults("en")
	p.InvertY, p.Sensitivity = true, 2
	f := session.Actions(bindings(t), core.ActionSnapshot{Tick: 1, LookX: 100, LookY: 50}, p, false)
	s, _ := verify(t, p, f)
	if x, y := s.Angles(); x != .5 || y != -.25 {
		t.Fatal(x, y)
	}
}

func TestFocusLossPausesAndRecords(t *testing.T) {
	p := settings.Defaults("en")
	f := session.Actions(bindings(t), core.ActionSnapshot{Tick: 1, MoveX: 1}, p, true)
	s, _ := verify(t, p, f, session.Frame{Tick: 2, Forward: 1})
	if !s.Paused() || s.Position()[2] != 3.2 {
		t.Fatal(s.Position())
	}
}

func TestReplayInvalid(t *testing.T) {
	_, b := verify(t, settings.Defaults("en"), session.Frame{Tick: 1, Run: true})
	bad := bytes.Clone(b)
	bad[len(bad)-8] ^= 1
	for _, data := range [][]byte{nil, b[:len(b)-1], b[:len(b)-50], bad, append(bytes.Clone(b), 1)} {
		if _, err := session.Replay(bytes.NewReader(data)); err == nil {
			t.Errorf("accepted invalid replay (%d bytes)", len(data))
		}
	}
}

func TestTenderDialogueReplay(t *testing.T) {
	s, err := session.NewStreaming(42, settings.Defaults("pt-BR"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var data bytes.Buffer
	rec, err := s.Record(&data)
	if err != nil {
		t.Fatal(err)
	}
	meetTender(t, s, rec.Step)
	step := func(frame session.Frame) {
		t.Helper()
		frame.Tick = s.Tick() + 1
		if err := rec.Step(frame); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range []session.TenderLine{session.TenderGreeting, session.TenderCode} {
		if line == session.TenderCode {
			step(session.Frame{Interact: true})
		}
		step(session.Frame{Command: session.BeginDialogue})
		if s.ActiveDialogue() != line {
			t.Fatal(s.ActiveDialogue(), line)
		}
		for range 12 {
			step(session.Frame{})
		}
		step(session.Frame{Command: session.Resume})
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := session.Replay(&data)
	if err != nil || got.Ticks != s.Tick() || got.Hash != s.Hash() {
		t.Fatal(got, err)
	}
	t.Logf("dialogue replay ticks=%d hash=%016x", got.Ticks, got.Hash)
}

func TestMapGateReplay(t *testing.T) {
	sc := mapRoute(t, "maps")
	s, err := session.NewStreaming(sc.Seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var recording bytes.Buffer
	rec, err := s.Record(&recording)
	if err != nil {
		t.Fatal(err)
	}
	var crossings []int
	p := autopilot.Offline(s, func(f session.Frame) error {
		before := s.Position()
		if err := rec.Step(f); err != nil {
			return err
		}
		after := s.Position()
		if after[0] < -9 && (after[2] < -44.5) != (before[2] < -44.5) {
			if !s.Hall().Gallery.Solved() || s.Hall().MapGate != 60 || s.MapGateLocked() {
				t.Fatalf("locked crossing at tick %d", s.Tick())
			}
			crossings = append(crossings, int(s.Tick()))
		}
		return nil
	})
	if err := p.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	if len(crossings) != 2 || s.Hall().Valves.Progress != 3 {
		t.Fatalf("expected entry and return before the valves, got %v", crossings)
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := session.Replay(&recording)
	if err != nil || got.Hash != s.Hash() || got.Ticks != s.Tick() {
		t.Fatalf("replay %+v: %v", got, err)
	}
	t.Logf("door crossings %v, replay %d ticks %016x", crossings, got.Ticks, got.Hash)
}
