//go:build !nullbackend

package main

import (
	"fmt"
	"image"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestPickUnderCursor(t *testing.T) {
	sim, err := session.New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	stock := sim.Inventory()
	const w, h = 97, 61
	for _, backend := range goldenBackends() {
		t.Run(string(backend), func(t *testing.T) {
			res, err := headless.RenderScene(headless.Options{Backend: backend, Width: w, Height: h, ShadowSize: 64, Render: func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
				bottle, err := r.CreateMesh(testscene.BottleMesh())
				if err != nil {
					return err
				}
				cube, err := r.CreateMesh(testscene.CubeMesh())
				if err != nil {
					return err
				}
				mask, err := r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaMask, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, AlphaCutoff: .5}})
				if err != nil {
					return err
				}
				target := stock.Bottles[6][2][46]
				pos := target.Position
				v := testscene.View(w, h)
				v.View = mgl32.LookAtV(pos.Add(mgl32.Vec3{.55, 0, 0}), pos, mgl32.Vec3{0, 1, 0})
				p.Views = []gfx.View{v}
				white := mgl32.Vec4{1, 1, 1, 1}
				// Put an alpha-tested occluder in front of the marked bottle.
				front := stock.Racks[6].ID
				p.Instances = []gfx.Instance{{Entity: front, Mesh: cube, Material: mask, Color: white, Transform: mgl32.Translate3D(pos[0]+.2, pos[1], pos[2]).Mul4(mgl32.Scale3D(.01, .04, .04))}}
				for _, row := range stock.Bottles[6] {
					for _, item := range row {
						p.Instances = append(p.Instances, gfx.Instance{Entity: item.ID, Mesh: bottle, Color: white, Transform: mgl32.Translate3D(item.Position.Elem()).Mul4(mgl32.Scale3D(.068, .115, .068))})
					}
				}
				if err := headless.RenderSettled(r, p, img.Pix); err != nil {
					return err
				}
				for i, want := range []uuid.UUID{target.ID, front} {
					p.Instances[0].Color[3] = float32(i)
					if err := r.Render(p); err != nil {
						return err
					}
					ids, err := r.ReadIDs(p)
					if err != nil {
						return err
					}
					got := ids.At(w/2, h/2)
					if got != want {
						return fmt.Errorf("alpha=%d picked %v, want %v (RGB %v)", i, got, want, ids.Pixels[(w*h/2)*4:][:3])
					}
					if ids.At(-1, 0) != (uuid.UUID{}) || ids.At(w, 0) != (uuid.UUID{}) {
						return fmt.Errorf("out of bounds hit")
					}
				}
				return nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			if res.Shutdown != nil {
				t.Fatal(res.Shutdown)
			}
		})
	}
}
