// Command headless renders the engine's test scene offscreen, with no
// window, and writes it as a PNG.
//
//	headless -backend vulkan -out scene.png
//
// Backends: software (wgpu's CPU interpreter, works everywhere), vulkan,
// dx12, metal, gles, and null (no GPU work; the image is blank). The
// default is the platform's primary backend.
//
// Built with -tags agentapi it also hosts the simulation and the agent API
// (blueprint §10, §11): with -agent-socket and -token-file it serves the
// API on a Unix socket until SIGINT or SIGTERM instead of rendering an
// image (see package headless). A build without the tag links none of it.
//
// Built with -tags nullbackend it has the null backend only and links no
// GPU or FFI library: a fully static binary (blueprint §1, §15.16).
package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"os"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/cmd/internal/windowcfg"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "headless:", err)
		if errors.Is(err, gfx.ErrNoAdapter) {
			os.Exit(3)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	return headless.Command{
		Scenes:   projectScenes(),
		AddFlags: addProjectFlags,
	}.Run(args)
}

func projectScenes() map[string]headless.Scene {
	return map[string]headless.Scene{"m3-skinned": skinnedScene, "m3-skinning-limit": skinningLimitScene}
}

func addProjectFlags(fs *flag.FlagSet) func(*headless.Options) (bool, error) {
	aa := windowcfg.AntiAliasing(fs, "off")
	route := fs.String("route", "", "render the final game camera of a Waterworks scenario")
	replay := addReplayFlags(fs)
	scenarios := addScenarioFlags(fs)
	farm := addFarmFlags(fs)
	return func(o *headless.Options) (bool, error) {
		if farm(o) {
			return true, serveFarmWorker()
		}
		scenarios(o)
		// An agent host's viewport.describe boxes store bottles by the
		// shapes the store view draws, and other entities by their mesh.
		o.LocalBounds = roomview.LocalBounds
		if handled, err := replay(); handled {
			return true, err
		}
		if *aa != "" {
			o.Render = func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
				if err := r.SetAntiAliasing(*aa); err != nil {
					return err
				}
				if err := r.PrewarmBuiltins(); err != nil {
					return err
				}
				return headless.RenderSettled(r, p, img.Pix)
			}
		}
		return false, configureRoute(o, *route, nil)
	}
}

func configureRoute(o *headless.Options, path string, probe routeProbe) error {
	if path == "" {
		return nil
	}
	if o.Scene != "" && o.Scene != "cubes" {
		return errors.New("-route and -scene cannot be combined")
	}
	host := &routeHost{file: path, probe: probe}
	o.WorldAssets = testscene.WaterworksAssets()
	o.Plugins = []core.Plugin{host}
	o.Build = host.capture
	return nil
}
