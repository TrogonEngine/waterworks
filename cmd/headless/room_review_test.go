//go:build !nullbackend

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/scenerender"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// Set the review camera before roomview culls actors against its frustum.
type reviewHost struct {
	routeHost
	fixed gfx.View
}

func (h *reviewHost) Build(a *core.App) error {
	if err := h.routeHost.Build(a); err != nil {
		return err
	}
	return a.AddSystem(core.PostUpdate, core.System{
		Name: "headless.review.camera", After: []string{scenerender.SystemExtract}, Before: []string{"roomview.presentation"},
		WritesRes: core.Types(core.T[*gfx.Packets]()),
		Run: func(ctx *core.SystemCtx) {
			pk := ctx.MustResource[*gfx.Packets]()
			if h.fixed.Width != 0 && pk.Extract(ctx.Time()) && len(pk.Back().Views) == 1 {
				pk.Back().Views[0] = h.fixed
			}
		},
	})
}

// TestFixedRoomReview writes review candidates only. Set GOD3_ROOM_REVIEW
// to a fresh output directory and select a Vulkan driver before running.
func TestFixedRoomReview(t *testing.T) {
	root := os.Getenv("GOD3_ROOM_REVIEW")
	if root == "" {
		t.Skip("set GOD3_ROOM_REVIEW to a directory for review candidates")
	}

	type shot struct {
		name    string
		eye, at mgl32.Vec3
		fov     float32
	}
	type v = mgl32.Vec3
	for i, shots := range [][4]shot{
		{
			{"entrada", v{0, 2, 3.85}, v{0, 1, -1}, 65},
			{"alavanca", v{1.5, 1.9, 1}, v{3.65, 1.2, -1}, 48},
			{"placa", v{-.8, 1.9, .1}, v{0, 1.3, -3.9}, 57},
			{"lado-sul", v{1.8, 1.7, -2.4}, v{-2, 1, 2}, 58},
		}, {
			{"descida", v{-1.45, 1.7, -5.1}, v{-1.1, -2.1, -13.4}, 61},
			{"rampa", v{2.4, -1.6, -18.6}, v{-.5, -1.7, -11.4}, 66},
			{"patamar", v{-2.55, .4, -12.1}, v{-.1, -4, -22.3}, 58},
			{"fusivel", v{-2.75, -1.8, -22.05}, v{-1.25, -3.05, -23.4}, 65},
		}, {
			{"bombas", v{0, -1, -25.1}, v{0, -1.8, -34.4}, 68},
			{"passarela", v{-10, 1.1, -42.6}, v{0, -2.1, -33.3}, 65},
			{"operador", v{3, -3, -29}, v{-.5, -3, -32}, 63},
			{"janelas", v{-5.6, 1.5, -38.6}, v{.2, .8, -24.3}, 56},
		}, {
			{"galeria", v{-14.3, -1.4, -30.4}, v{-22, -3, -34.4}, 69},
			{"quadro", v{-20.2, -3.1, -31.7}, v{-20.2, -3.61, -34.15}, 53},
			{"painel", v{-20.2, -2.7, -36.25}, v{-20.2, -2.7, -39.9}, 56},
			{"retorno", v{-27.2, -1.32, -38.2}, v{-14.2, -3.1, -34.2}, 65},
		}, {
			{"vestibulo", v{18.65, -1.55, -26.74}, v{16.15, -3.42, -27.29}, 61},
			{"corredor-6", v{26.2, -2.95, -29.2}, v{26.2, -3.19, -40}, 64},
			{"amostra", v{28.25, -3.26, -32.64}, v{29, -3.27, -32.74}, 56},
			{"estantes", v{17, -.16, -26.96}, v{28.2, -3.3, -34.4}, 69},
		}, {
			{"mapa", v{-10.6, 1, -51.15}, v{-10.6, 1.3, -62}, 58},
			{"bombas", v{-8.85, 1, -56.4}, v{-16.54, 1.5, -56.4}, 49},
			{"vale", v{-15.6, 2, -59.6}, v{-4.66, .32, -56.4}, 63},
			{"mosaico", v{-14.7, 3.78, -51.5}, v{-10.6, -.8, -57}, 69},
		}, {
			{"deposito", v{10, -1.2, -47.6}, v{10, -3.6, -60}, 70},
			{"baias", v{5, -2.9, -52.7}, v{1.6, -3.8, -56}, 60},
			{"mesa", v{12.6, -1.6, -61.6}, v{10, -3, -65.6}, 58},
			{"capataz", v{17.5, -2.5, -62.6}, v{13, -3.7, -65}, 58},
		}, {
			{"portao", v{0, 1.7, 43.2}, v{-2, .2, 30}, 64},
			{"bacia", v{4.2, 3.2, 30}, v{13, -1.6, 21}, 62},
			{"roda", v{5.2, 1.7, 24.2}, v{7.6, 1, 22}, 50},
			{"cerca", v{-15.5, 1.6, 36}, v{-17.4, .2, 25}, 60},
		},
	} {
		t.Run(fmt.Sprintf("refgame.r%d.review", i+1), func(t *testing.T) {
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			out := filepath.Join(root, fmt.Sprintf("room%d", i+1))
			check(os.MkdirAll(out, 0755))
			route := [...]string{"scenarios/refgame/slice", "scenarios/refgame/slice", "scenarios/refgame/slice", "scenarios/refgame/gallery", "captures/aisle6", "captures/lectern", "captures/depot", "captures/finale"}[i]
			f, err := os.Open(filepath.Join("../../testdata", route+".json"))
			check(err)
			sc, err := autopilot.Parse(f)
			check(err)
			check(f.Close())
			if stop := [...]string{"powered", "fuse", "pumps", "gallery", "", "", "", ""}[i]; stop != "" {
				end := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Assert == stop })
				if end < 0 {
					t.Fatal(stop)
				}
				// Stop on the lower landing before stepping onto the fuse.
				if i == 1 {
					if end < 2 || sc.Steps[end-1].Walk == nil {
						t.Fatal("expected a final walk onto the fuse ledge")
					}
					end -= 2
				}
				sc.Capture, sc.Mutation, sc.Steps = true, nil, sc.Steps[:end+1]
			}
			data, err := json.Marshal(sc)
			check(err)
			file := filepath.Join(t.TempDir(), "route.json")
			check(os.WriteFile(file, data, 0600))
			const w, h = 1280, 720
			o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h}
			plugins, err := waterworksPlugins(o)
			check(err)
			host := &reviewHost{routeHost: routeHost{file: file, streaming: true}}
			renderer := render.NewPlugin(render.Config{VRAMBudget: 1 << 30})
			app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
			check(app.Start())
			defer func() { check(app.Shutdown()) }()
			r := app.MustResource[gfx.Renderer]().(*render.Renderer)
			check(r.SetPreset("Default"))
			check(r.PrewarmBuiltins())
			_, err = host.capture(app, r, w, h)
			check(err)
			before, tick := host.sim.Hash(), host.sim.Tick()
			pk := app.MustResource[*gfx.Packets]()
			seen := map[[32]byte]bool{}
			for j, s := range shots {
				host.fixed = headless.Camera(w, h, s.eye, s.at, s.fov)
				pk.Invalidate()
				check((core.ManualDriver{}).Step(app))
				check(host.presentationErr)
				p, ok := pk.Front()
				if !ok || len(p.Views) != 1 || p.Views[0] != host.fixed || len(p.Instances) == 0 {
					t.Fatal("fixed review view unavailable")
				}
				img := image.NewNRGBA(image.Rect(0, 0, w, h))
				check(headless.RenderSettled(r, p, img.Pix))
				check(renderer.Err())
				if before != host.sim.Hash() || tick != host.sim.Tick() {
					t.Fatal("moved simulation")
				}
				key := sha256.Sum256(img.Pix)
				lo, hi := 765, 0
				for k := 0; k < len(img.Pix); k += 4 {
					l := int(img.Pix[k]) + int(img.Pix[k+1]) + int(img.Pix[k+2])
					lo, hi = min(lo, l), max(hi, l)
				}
				if hi-lo < 32 {
					t.Fatal("blank review frame", s.name)
				}
				if seen[key] {
					t.Fatal("duplicate capture", s.name)
				}
				seen[key] = true
				stats := r.Stats().Memory
				if stats.Total > 1<<30 || stats.OverBudget > 0 {
					t.Fatal("review exceeded budget", stats)
				}
				path := filepath.Join(out, fmt.Sprintf("%02d-%s.png", j+1, s.name))
				writePNG(t, path, img)
				t.Logf("%s at tick %d hash %016x on %s", path, host.sim.Tick(), before, r.Caps().Adapter)
			}
		})
	}
}
