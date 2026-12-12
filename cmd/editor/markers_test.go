//go:build !nullbackend

package main

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/trogon/plugins/render/wgpu"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"os"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/contracts/physics"
	"github.com/trogonengine/trogon/contracts/world"
)

func TestPickOverlappingHandles(t *testing.T) {
	e := playEditor(t)
	for range 4 {
		if err := e.nextRoom(); err != nil {
			t.Fatal(err)
		}
	}
	e.mode = selectTool
	leaf := e.rows[slices.IndexFunc(e.rows, func(r entry) bool { return r.bottle })].id
	st, _ := world.StoreOf(e.doc.World())
	obj, _ := st.Lookup(leaf)
	pivot := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform).Position
	e.focus = pivot.Sub(vec{0, .85, 0})
	e.refresh()
	v, _ := world.StoreOf(e.view)
	eye := v.Get(e.camera, world.TransformComponentID).(*world.Transform).Position
	light, trigger := world.DeriveID(331, 1), world.DeriveID(331, 2)
	for i, id := range []uuid.UUID{light, trigger} {
		o, err := st.Spawn(id)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := st.Add(o, world.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		tr := world.IdentityTransform()
		tr.Position = eye.Add(pivot.Sub(eye).Mul(.2 + float32(i)*.2))
		*raw.(*world.Transform) = tr
		if i == 0 {
			if _, err := st.Add(o, gfx.SceneLightComponentID); err != nil {
				t.Fatal(err)
			}
		} else {
			raw, err = st.Add(o, physics.ColliderComponentID)
			if err != nil {
				t.Fatal(err)
			}
			raw.(*physics.Collider).Trigger = true
		}
	}
	st.Propagate()
	if err := e.syncRows(nil); err != nil {
		t.Fatal(err)
	}
	e.refresh()
	hits := e.markerHits()
	if len(hits) < 2 || hits[0].Label != "L" || hits[1].Label != "T" {
		t.Fatal(hits)
	}
	for _, name := range strings.Split("software,"+os.Getenv("GOD3_GOLDEN_BACKENDS"), ",") {
		backend := gfx.Backend(strings.TrimSpace(name))
		if backend != gfx.BackendSoftware && backend != gfx.BackendVulkan {
			continue
		}
		t.Run(name, func(t *testing.T) {
			e.cycle = pickCycle{}
			app := core.NewApp(wgpu.NewPlugin(wgpu.Config{Backend: backend}), render.NewPlugin(render.Config{ShadowSize: 64}))
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := app.Shutdown(); err != nil {
					t.Error(err)
				}
			}()
			r := app.MustResource[gfx.Renderer]().(*render.Renderer)
			if err := r.PrewarmBuiltins(); err != nil {
				t.Fatal(err)
			}
			mesh, err := r.CreateMesh(testscene.BottleMesh())
			if err != nil {
				t.Fatal(err)
			}
			view := testscene.View(161, 101)
			view.View = mgl32.LookAtV(eye, pivot, vec{0, 1, 0})
			view.Proj = gfx.PerspectiveReverseZ(fov, 161.0/101, .05)
			packet := &gfx.FramePacket{Views: []gfx.View{view}, Instances: []gfx.Instance{{Mesh: mesh, Entity: leaf, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(pivot.Elem()).Mul4(mgl32.Scale3D(.068, .115, .068))}}}
			for i, want := range []uuid.UUID{light, trigger, leaf, light} {
				cx, cy, _ := e.projection()
				e.queuePick(cx, cy, false, false)
				if err := r.Render(packet); err != nil {
					t.Fatal(err)
				}
				ids, err := r.ReadIDs(packet)
				if err != nil {
					t.Fatal(err)
				}
				e.applyPick(e.pendingPick, ids.At(80, 50))
				if got := e.rows[e.selected]; got.id != want {
					t.Fatalf("click %d selected %s, want %v", i, got.name, want)
				}
			}
		})
	}
}
