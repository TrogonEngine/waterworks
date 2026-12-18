package session

import (
	"testing"
	"uuid"

	"github.com/trogonengine/waterworks/game/settings"
)

func freshCampaign(t *testing.T) *Session {
	t.Helper()
	s, err := NewStreaming(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func TestContinueObjectives(t *testing.T) {
	s := freshCampaign(t)
	p := Progress{Powered: true, Pumps: true, Valves: 3, Dials: [4]int{1, 3, 2, 1}, Switch: true, Crank: true, Wheel: true}
	p.Consumed = [6]uuid.UUID{s.CarriableID(0), s.CarriableID(1), s.CarriableID(5)}
	before := s.Position()
	if err := s.Continue(p); err != nil {
		t.Fatal(err)
	}
	if s.Position() != before || s.SimulationTick() != 0 || s.SluiceActive() || s.hall.Door != 0 || s.hall.OnPlate ||
		s.hall.Depot.Idle() != DepotTenders || !s.hall.Yard.Full() || s.hall.MapGate != 60 || s.hall.Valves.Gate != 60 ||
		!s.hall.Store.Analysed || s.Shelved(1) || s.Shelved(5) || !s.Shelved(2) {
		t.Fatal("bad resume state")
	}
	for i := range 4 {
		if err := s.Step(Frame{Tick: uint64(i + 1)}); err != nil {
			t.Fatal(err)
		}
		if s.Progress() != p {
			t.Fatal("objectives changed after resume", s.Progress())
		}
	}
	if err := s.Continue(p); err == nil {
		t.Fatal("overwrote live simulation")
	}
}

func TestContinueInventory(t *testing.T) {
	for _, i := range []int{-1, 0, 3} {
		s := freshCampaign(t)
		p := Progress{Powered: true, Fuse: i < 0, Pumps: i >= 0}
		if i >= 0 {
			p.Bottle = s.CarriableID(i)
		}
		if err := s.Continue(p); err != nil {
			t.Fatal(err)
		}
		if s.Carried() != i || s.Progress() != p || (i >= 0 && s.Shelved(i)) || (i < 0 && s.hall.FuseRoom != (uuid.UUID{})) {
			t.Fatal(i, s.Progress())
		}
	}
}

func TestRejectInvalidProgress(t *testing.T) {
	s := freshCampaign(t)
	id := s.CarriableID(2)
	hash := s.Hash()
	for _, p := range []Progress{
		{Pumps: true}, {Powered: true, Fuse: true, Pumps: true}, {Valves: 4}, {Crank: true}, {Wheel: true},
		{Powered: true, Pumps: true, Dials: [4]int{-1}},
		{Powered: true, Pumps: true, Bottle: uuid.UUID{42}},
		{Powered: true, Pumps: true, Bottle: id, Consumed: [6]uuid.UUID{id}},
		{Powered: true, Pumps: true, Consumed: [6]uuid.UUID{id, id}},
		{Powered: true, Pumps: true, Bottle: id, Consumed: [6]uuid.UUID{s.SampleID()}},
	} {
		if err := s.Continue(p); err == nil || s.Hash() != hash {
			t.Fatalf("applied bad record %+v", p)
		}
	}
}
