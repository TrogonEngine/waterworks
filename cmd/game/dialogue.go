package main

import (
	menu "github.com/trogonengine/waterworks/game/ui"
)

// Other modal actions take priority. Restoring a checkpoint can already
// have a line in progress, in which case no new command is needed.
func (c *client) tenderDialogue() menu.Result {
	if line := c.sim.ActiveDialogue(); line != 0 {
		c.menu.ShowDialogue(line)
		return menu.Result{}
	}
	if c.dev != nil && c.dev.benchmarking() {
		return menu.Result{}
	}
	return c.menu.ShowDialogue(c.sim.TenderDialogue())
}
