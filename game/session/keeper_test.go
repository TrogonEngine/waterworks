package session

import (
	"slices"
	"testing"
)

func TestKeeperStateMachine(t *testing.T) {
	var s Session
	if err := s.loadKeeper(); err != nil {
		t.Fatal(err)
	}
	type change struct {
		Tick int
		Name string
	}
	runSequence := func(carry bool) []change {
		var m Motion
		var changes []change
		for tick := range 150 {
			prev := m.Clock
			m.advance(s.rig.Clips, tick < 95 || tick >= 114, tick >= 10 && tick < 114, tick >= 60, carry)
			if !prev.Started || prev.Current != m.Clock.Current {
				changes = append(changes, change{tick, s.rig.Clips[m.Clock.Current].Name})
			}
		}
		return changes
	}
	for _, carry := range []bool{false, true} {
		want := []change{{0, "idle"}, {10, "walk"}, {60, "run"}, {95, "fall"}, {114, "land"}, {122, "idle"}}
		if carry {
			for i := range want {
				want[i].Name += "_carry"
			}
		}
		for range 2 {
			if got := runSequence(carry); !slices.Equal(got, want) {
				t.Fatal(got)
			}
		}
	}
}

func BenchmarkKeeperSocket(b *testing.B) {
	var s Session
	if err := s.loadKeeper(); err != nil {
		b.Fatal(err)
	}
	s.hall.Motion.advance(s.rig.Clips, true, true, true, true)
	b.ReportAllocs()
	for b.Loop() {
		s.rig.Socket(s.hall.Motion.Clock, s.handR)
	}
}
