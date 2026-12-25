package main

import (
	"github.com/trogonengine/trogon/editor/ui"
	"github.com/trogonengine/trogon/text/shape"
)

// Each panel host owns its typefaces and shaping state.
func newPanelHost() *ui.Host { return &ui.Host{Shaper: new(shape.Shaper)} }
