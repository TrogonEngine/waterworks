package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// TestGoldenStoreMeshletCulling looks down aisle 6 (§16.4 room 5): the
// racks must hide at least 70% of the store's bottle meshlets from the
// depth pyramid, and the image must equal the one drawn without
// occlusion culling.
func TestGoldenStoreMeshletCulling(t *testing.T) {
	const w, h = 1280, 720
	for _, backend := range goldenBackends(t) {
		if backend != gfx.BackendVulkan {
			continue
		}
		draw := func(t *testing.T, occ bool) ([]byte, render.MeshletVisibility) {
			var out []byte
			var vis render.MeshletVisibility
			o := headless.Options{Backend: backend, Width: w, Height: h,
				NoOcclusion: !occ, Logger: slog.New(slog.DiscardHandler),
				Render: func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
					if err := headless.RenderSettled(r, p, img.Pix); err != nil {
						return err
					}
					// A second frame culls against the history of the first.
					if err := r.Render(p); err != nil {
						return err
					}
					if err := r.ReadView(0, img.Pix); err != nil {
						return err
					}
					out = slices.Clone(img.Pix)
					if occ {
						var err error
						vis, err = r.MeshletVisibility(0, p.Views[0])
						return err
					}
					return nil
				}}
			if err := configureRoute(&o, routeHost{file: "../../testdata/captures/aisle6.json"}); err != nil {
				t.Fatal(err)
			}
			_, err := headless.RenderScene(o)
			if errors.Is(err, gfx.ErrNoAdapter) {
				t.Skipf("no %s adapter: %v", backend, err)
			}
			if err != nil {
				t.Fatal(err)
			}
			return out, vis
		}
		on, vis := draw(t, true)
		off, _ := draw(t, false)
		culled := vis.Outside + vis.Occluded
		inside := vis.Meshlets - vis.Outside + vis.Backfacing
		t.Logf("aisle 6: %d meshlets, %d visible, %d outside the frustum, %d facing away, %d occluded (%.1f%% culled; occlusion %.1f%% of all, %.1f%% of those in the frustum)",
			vis.Meshlets, vis.Visible, vis.Outside-vis.Backfacing, vis.Backfacing, vis.Occluded, 100*float64(culled)/float64(vis.Meshlets),
			100*float64(vis.Occluded)/float64(vis.Meshlets), 100*float64(vis.Occluded)/float64(inside))
		if vis.Meshlets < 9000 || culled*10 < vis.Meshlets*7 || vis.Occluded*10 < inside*7 {
			t.Fatalf("aisle 6 culled %d of %d meshlets", culled, vis.Meshlets)
		}
		if !bytes.Equal(on, off) {
			img := func(p []byte) *image.NRGBA {
				return &image.NRGBA{Pix: p, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
			}
			d := compareImages(img(on), img(off))
			dir := t.TempDir()
			writePNG(t, filepath.Join(dir, "occlusion-on.png"), img(on))
			writePNG(t, filepath.Join(dir, "occlusion-off.png"), img(off))
			t.Fatalf("occlusion culling changed aisle 6: %+v; images in %s", d, dir)
		}
		return
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for the store capture")
}

// TestGoldenStoreFocus views the sample from the aisle twice: with the
// Keeper still at the aisle's mouth, and standing in front of it, where
// four light brackets frame it (a shape cue, §16.4 room 5). Only the
// second view may have them, beside the sample on both sides.
func TestGoldenStoreFocus(t *testing.T) {
	const w, h = 1280, 720
	for _, backend := range goldenBackends(t) {
		if backend != gfx.BackendVulkan {
			continue
		}
		f, err := os.Open("../../testdata/scenarios/refgame/store.json")
		if err != nil {
			t.Fatal(err)
		}
		sc, err := autopilot.Parse(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		end := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Assert == "sample" })
		if end < 2 || sc.Steps[end-1].Walk == nil {
			t.Fatal("expected a walk to the sample stop")
		}
		target := mgl32.Vec3{28.97, -3.31, -32.744}
		view := headless.Camera(w, h, mgl32.Vec3{28.55, -3.05, -32.25}, target, 56)
		shoot := func(steps []autopilot.Step) *image.NRGBA {
			c := sc
			c.Capture, c.Mutation, c.Steps = true, nil, steps
			data, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			route := filepath.Join(t.TempDir(), "route.json")
			if err := os.WriteFile(route, data, 0600); err != nil {
				t.Fatal(err)
			}
			o := headless.Options{Backend: backend, Width: w, Height: h, Logger: slog.New(slog.DiscardHandler),
				Render: func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
					p.Views[0] = view
					return headless.RenderSettled(r, p, img.Pix)
				}}
			if err := configureRoute(&o, routeHost{file: route}); err != nil {
				t.Fatal(err)
			}
			res, err := headless.RenderScene(o)
			if errors.Is(err, gfx.ErrNoAdapter) {
				t.Skipf("no %s adapter: %v", backend, err)
			}
			if err != nil {
				t.Fatal(err)
			}
			return res.Image
		}
		away, near := shoot(slices.Clone(sc.Steps[:end-1])), shoot(slices.Clone(sc.Steps[:end+1]))
		if dir := os.Getenv("GOD3_ROOM_REVIEW"); dir != "" {
			writePNG(t, filepath.Join(dir, "store-focus-away.png"), away)
			writePNG(t, filepath.Join(dir, "store-focus.png"), near)
		}
		// Count light, neutral pixels left and right of the sample, within
		// 0.15 m of it (the Keeper's body may cover the far wall).
		vp := view.Proj.Mul4(view.View)
		px := func(p mgl32.Vec3) (int, int) {
			q := vp.Mul4x1(p.Vec4(1))
			return int((q[0]/q[3]*.5 + .5) * w), int((.5 - q[1]/q[3]*.5) * h)
		}
		cx, cy := px(target)
		x0, y0 := px(target.Add(mgl32.Vec3{0, .2, -.15}))
		x1, y1 := px(target.Add(mgl32.Vec3{0, -.2, .15}))
		bright := func(img *image.NRGBA) (left, right int) {
			for y := max(0, min(y0, y1)); y < min(h, max(y0, y1)); y++ {
				for x := max(0, min(x0, x1)); x < min(w, max(x0, x1)); x++ {
					c := img.NRGBAAt(x, y)
					lo, hi := min(c.R, c.G, c.B), max(c.R, c.G, c.B)
					if int(c.R)+int(c.G)+int(c.B) < 540 || hi-lo > 30 {
						continue
					}
					if x < cx {
						left++
					} else {
						right++
					}
				}
			}
			return left, right
		}
		al, ar := bright(away)
		nl, nr := bright(near)
		t.Logf("light neutral pixels left and right of the sample at %d,%d: away %d+%d, in front %d+%d", cx, cy, al, ar, nl, nr)
		if nl < al+100 || nr < ar+100 {
			t.Fatalf("the brackets do not frame the sample: away %d+%d, in front %d+%d", al, ar, nl, nr)
		}
		return
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for the store capture")
}
