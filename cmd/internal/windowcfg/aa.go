package windowcfg

import (
	"flag"
	"fmt"

	"github.com/trogonengine/trogon/render"
)

// AntiAliasing registers the same override for all Waterworks render hosts.
// An omitted flag leaves mode selection to the host.
func AntiAliasing(fs *flag.FlagSet, label string) *render.AntiAliasing {
	var mode render.AntiAliasing
	fs.Func("aa", fmt.Sprintf("scene anti-aliasing (auto, off, fxaa, msaa4x), default %s", label), func(value string) error {
		switch v := render.AntiAliasing(value); v {
		case render.AAAuto, render.AAOff, render.AAFXAA, render.AAMSAA4x:
			mode = v
			return nil
		default:
			return fmt.Errorf("unknown anti-aliasing %q, choose auto, off, fxaa or msaa4x", value)
		}
	})
	return &mode
}
