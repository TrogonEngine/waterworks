// Package gamelook has the colours of the game's screen files, for the game
// and for tools that show those files as the game does.
package gamelook

import (
	"github.com/trogonengine/ui/screen"
	"github.com/trogonengine/ui/theme/material3"
	"github.com/trogonengine/ui/widget"
)

// New returns the look of the game.
func New() *screen.Look {
	look := material3.NewDark(widget.Hex(0xf3be68))
	c := &look.Colors
	c.Primary, c.OnPrimary = widget.Hex(0xf3be68), widget.Hex(0x102f31)
	c.Surface, c.OnSurface = widget.Hex(0x102f31), widget.Hex(0xfff5dd)
	c.SurfaceVariant, c.OnSurfaceVariant = widget.Hex(0x3f706d), widget.Hex(0xfff5dd)
	c.SecondaryContainer, c.OnSecondaryContainer = widget.Hex(0x1f4949), widget.Hex(0xfff5dd)
	return screen.MaterialLook(look)
}
