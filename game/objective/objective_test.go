package objective_test

import (
	"testing"

	"github.com/trogonengine/waterworks/game/objective"
)

func TestOneWinner(t *testing.T) {
	var initial objective.State
	power := objective.Rule{Activate: 1}
	pickup := objective.Rule{Required: 1, Take: 1, To: 1}
	consume := objective.Rule{From: 1, To: 2, Consume: 1, Activate: 2}
	powered, i := initial.Resolve(pickup, power, pickup)
	if i != 1 || powered != (objective.State{Active: 1}) {
		t.Fatal("preconditions", powered, i)
	}
	carrying, i := powered.Resolve(power, pickup, consume)
	if i != 1 || carrying != (objective.State{Active: 1, Held: 1, Stage: 1}) {
		t.Fatal("chained activation", carrying, i)
	}
	done, i := carrying.Resolve(consume, consume)
	if i != 0 || done != (objective.State{Active: 3, Spent: 1, Stage: 2}) {
		t.Fatal("duplicate consumption", done, i)
	}
	if again, i := done.Resolve(consume, objective.Rule{From: 2, Take: 1}, objective.Rule{From: 2, Consume: 1}); i != -1 || again != done {
		t.Fatal("reused spent item", again, i)
	}
	if restored, i := carrying.Resolve(consume); i != 0 || restored != done {
		t.Fatal("restored", restored)
	}
}

func TestAtomicRequirements(t *testing.T) {
	s := objective.State{Held: 1, Active: 1}
	for _, r := range []objective.Rule{{Consume: 3, Activate: 2}, {Required: 3, Take: 2}, {Take: 3}, {Activate: 3}, {}} {
		if next, i := s.Resolve(r); i != -1 || next != s {
			t.Fatal("partial change", r, next)
		}
	}
}

func TestHoldEdge(t *testing.T) {
	var elapsed, edges int
	for range 8 {
		var ready bool
		elapsed, ready = objective.Hold(elapsed, 3, true, true)
		if ready {
			edges++
		}
	}
	if elapsed != 3 || edges != 1 {
		t.Fatal(elapsed, edges)
	}
	if n, ok := objective.Hold(2, 3, false, true); n != 0 || ok {
		t.Fatal("left area")
	}
	if n, ok := objective.Hold(2, 3, true, false); n != 0 || ok {
		t.Fatal("released")
	}
}
