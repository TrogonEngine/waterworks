package main

import (
	"github.com/trogonengine/trogon/plugins/text/shape"
	"github.com/trogonengine/trogon/plugins/ui"
)

// Each panel host owns its typefaces and shaping state.
func newPanelHost() *ui.Host { return &ui.Host{Shaper: new(shape.Shaper)} }
