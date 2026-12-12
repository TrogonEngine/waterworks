package main

import (
	"context"
	"errors"
	"image"
	"log/slog"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/headless"
	assetsplugin "github.com/trogonengine/trogon/plugins/assets"
	"github.com/trogonengine/trogon/plugins/assets/bake"
	"github.com/trogonengine/trogon/plugins/assets/bake/glbtest"
	"github.com/trogonengine/trogon/plugins/render"
)

// TestDrawMeshPast16BitIndices is the hard-limit case of §15.12 end to
// end: a glTF mesh of 67,600 vertices is baked (32-bit indices), loaded by
// the asset registry, uploaded and drawn on the software backend. The
// grid's top rows use only vertices past 65,535; if any stage cut indices
// to 16 bits they would wrap to the bottom rows and the top of the grid
// would not be drawn.
func TestDrawMeshPast16BitIndices(t *testing.T) {
	skipUnderRace(t)
	const n = 130 // 4 * 130² vertices
	guid := assets.MustParseGUID("5f0c1a52-3b7e-4d0a-9c61-2e8f4b7d9a10")
	in := bake.NewImportContext("models/grid.glb", guid, glbtest.Grid(n), nil, assets.Limits{}, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	src := assetsplugin.NewMemSource()
	for _, o := range in.Outputs() {
		if err := src.Put(o.Data); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := assetsplugin.NewRegistry(assetsplugin.RegistryConfig{Source: src, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	g := core.NewTaskGroup(context.Background(), "loaders", nil)
	defer func() { _ = g.Shutdown(5 * time.Second) }()
	if err := reg.Start(g); err != nil {
		t.Fatal(err)
	}
	a, err := reg.Load(t.Context(), in.GUIDOf(assets.KindMesh, "mesh/0"))
	if err != nil {
		t.Fatal(err)
	}
	m := a.(*assets.Mesh)
	if m.IndexFormat != assets.Index32 || m.VertexCount <= math.MaxUint16 {
		t.Fatalf("loaded mesh: %d vertices, index format %v", m.VertexCount, m.IndexFormat)
	}
	data, err := m.MeshData()
	if err != nil {
		t.Fatal(err)
	}

	const size = 96
	var img *image.NRGBA
	var proj mgl32.Mat4
	_, err = headless.RenderScene(headless.Options{Backend: gfx.BackendSoftware, Width: size, Height: size, Logger: slog.New(slog.DiscardHandler),
		Render: func(r *render.Renderer, p *gfx.FramePacket, out *image.NRGBA) error {
			id, err := r.CreateMesh(&data)
			if err != nil {
				return err
			}
			defer func() { _ = r.DestroyMesh(id) }()
			mat, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "grid", Params: gfx.MaterialParams{
				BaseColor: mgl32.Vec4{0.9, 0.9, 0.9, 1}, Roughness: 1}})
			if err != nil {
				return err
			}
			defer func() { _ = r.DestroyMaterial(mat) }()
			v := headless.Camera(size, size, mgl32.Vec3{0, 0, 2.6}, mgl32.Vec3{}, 60)
			proj = v.Proj.Mul4(v.View)
			*p = gfx.FramePacket{Frame: 1, Revision: 1, Views: []gfx.View{v},
				Sun:       gfx.DirectionalLight{Direction: mgl32.Vec3{0, -0.2, -1}, Color: mgl32.Vec3{2, 2, 2}},
				Instances: []gfx.Instance{headless.Instance(id, mat, mgl32.Ident4())}}
			if err := headless.RenderSettled(r, p, out.Pix); err != nil {
				return err
			}
			img = out
			return nil
		}})
	if errors.Is(err, gfx.ErrNoAdapter) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}

	// pixel returns the pixel a point of the grid lands on.
	pixel := func(x, y float32) (int, int) {
		c := proj.Mul4x1(mgl32.Vec4{x, y, 0, 1})
		return int((c[0]/c[3] + 1) / 2 * size), int((1 - c[1]/c[3]) / 2 * size)
	}
	luma := func(px, py int) int {
		p := img.Pix[py*img.Stride+px*4:]
		return (299*int(p[0]) + 587*int(p[1]) + 114*int(p[2])) / 1000
	}
	// The background: outside the grid, above it.
	bx, by := pixel(0, 1.15)
	bg := luma(bx, by)
	// Every pixel of a band in the top three rows of quads (vertices
	// 65,640 and up), and of a band in the middle, is drawn.
	step := 2 * float32(glbtest.GridHalf) / n
	bands := []struct {
		name string
		y    float32
	}{{"top rows (indices past 65,535)", 1 - 1.5*step}, {"middle rows", 0}}
	for _, b := range bands {
		x0, y := pixel(-0.9, b.y)
		x1, _ := pixel(0.9, b.y)
		for x := x0; x <= x1; x++ {
			if l := luma(x, y); l < bg+40 {
				out := t.TempDir()
				writePNG(t, filepath.Join(out, "grid.png"), img)
				t.Fatalf("%s: pixel (%d,%d) has luma %d, background %d: not drawn; image in %s", b.name, x, y, l, bg, out)
			}
		}
	}
}
