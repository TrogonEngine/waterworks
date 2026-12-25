package ui

import "github.com/trogonengine/trogon/core/contracts/ui"

// Loading describes the startup scope. Streaming at an openable door
// instead uses a HUD indicator and does not capture the player's input.
func Loading(c Translator, progress float32) ui.Panel {
	p := ui.Panel{Title: c.Format("loading.title", 0, nil), Subtitle: c.Format("loading.tip", 0, nil), Focus: -1}
	p.Add(ui.Item{Key: "loading.progress", Kind: ui.Progress, Value: min(1, max(0, progress)), Disabled: true})
	return p
}
