// Command keydoor runs a second map using Waterworks' objective rules.
// Walk onto the brass key, then hold use on the door for three ticks.
package main

import (
	"fmt"

	"github.com/trogonengine/waterworks/game/objective"
)

const corridor = "#.K..D.#"
const (
	findKey uint16 = iota
	unlockDoor
	escaped
)
const (
	brassKey objective.Mask = 1
	door     objective.Mask = 1
)

// The complete simulation checkpoint includes a partial turn of the key.
type game struct {
	x, turning int
	progress   objective.State
}

func (g *game) step(move int, use bool) {
	if g.progress.Stage == escaped {
		return
	}
	if move == 1 || move == -1 {
		dest := g.x + move
		if corridor[dest] != '#' && (corridor[g.x] != 'D' || move < 0) {
			g.x = dest
		}
	}
	cell := corridor[g.x]
	grab := objective.Rule{From: findKey, To: unlockDoor, Take: brassKey}
	open := objective.Rule{From: unlockDoor, To: escaped, Consume: brassKey, Activate: door}
	var ready bool
	g.turning, ready = objective.Hold(g.turning, 3, cell == 'D' && g.progress.Allows(open), use)
	switch {
	case use && cell == 'K':
		g.progress, _ = g.progress.Resolve(grab)
	case ready:
		g.progress, _ = g.progress.Resolve(open)
	}
}

func main() {
	g := game{x: 1}
	g.step(1, true)
	g.step(1, false)
	g.step(1, false)
	g.step(1, true)
	checkpoint := g
	g.step(-1, true)
	fmt.Printf("left doorway, hold %d, key held %t\n", g.turning, g.progress.Held == brassKey)
	g = checkpoint
	g.step(0, true)
	g.step(0, true)
	fmt.Printf("restored, door open %t, key spent %t\n", g.progress.Active == door, g.progress.Spent == brassKey)
}
