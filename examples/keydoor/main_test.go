package main

import "testing"

func TestKeyDoor(t *testing.T) {
	g := game{x: 1}
	for range 4 {
		g.step(1, false)
	}
	for range 4 {
		g.step(0, true)
	}
	if g.turning != 0 || g.progress.Stage != findKey || corridor[g.x] != 'D' {
		t.Fatal("unlocked without key", g)
	}
	for range 3 {
		g.step(-1, false)
	}
	g.step(0, true)
	g.step(0, true)
	if g.progress.Held != brassKey || g.progress.Stage != unlockDoor {
		t.Fatal("pickup", g)
	}
	for range 3 {
		g.step(1, true)
	}
	saved := g
	if saved.turning != 1 {
		t.Fatal("no partial hold", saved)
	}
	g.step(-1, true)
	if g.turning != 0 || g.progress != saved.progress {
		t.Fatal("leaving did not cancel", g)
	}
	g.step(1, true)
	g.step(0, false)
	if g.turning != 0 || g.progress != saved.progress {
		t.Fatal("release did not cancel", g)
	}
	g.step(0, true)
	if g != saved {
		t.Fatal("different restart", g)
	}
	g.step(0, true)
	if g.progress.Active != 0 {
		t.Fatal("early switch")
	}
	g.step(0, true)
	if g.progress.Active != door || g.progress.Held != 0 || g.progress.Spent != brassKey || g.progress.Stage != escaped {
		t.Fatal("unlock", g)
	}
	restored := saved
	for range 5 {
		restored.step(0, true)
	}
	if restored != g {
		t.Fatal("restore or repeated use diverged", restored, g)
	}
}
