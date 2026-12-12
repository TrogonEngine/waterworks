//go:build !nullbackend

package main

import (
	"image"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

// A subpixel lamp hits exactly one pixel at the centre. Compare only the
// halo, leaving the original HDR value free to go through tone mapping.
func TestBloomFireflyClamp(t *testing.T) {
	skipUnderRace(t)
	const size = 64
	for _, backend := range goldenBackends() {
		t.Run(string(backend), func(t *testing.T) {
			var frames [][]byte
			draw := func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
				mesh, err := r.CreateMesh(testscene.CubeMesh())
				if err != nil {
					return err
				}
				p.Views[0] = gfx.View{Width: size, Height: size, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}
				p.Sun = gfx.DirectionalLight{}
				p.Environment = gfx.Environment{NoAO: true, Bloom: .25}
				p.Instances = []gfx.Instance{{Mesh: mesh, Transform: mgl32.Translate3D(.034, -.034, -4).Mul4(mgl32.Scale3D(.03, .03, .03)), Color: mgl32.Vec4{1, 1, 1, 1}}}
				for _, level := range []float32{1, 8, 1024, 32768} {
					mat, err := r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{Emissive: mgl32.Vec3{level, level, level}, Roughness: .5}})
					if err != nil {
						return err
					}
					p.Instances[0].Material = mat
					p.Revision++
					if err := headless.RenderSettled(r, p, img.Pix); err != nil {
						return err
					}
					frames = append(frames, append([]byte(nil), img.Pix...))
				}
				return nil
			}
			renderGolden(t, backend, goldenCase{scene: "cubes", width: size, height: size, render: draw})
			var halo [4]int
			const centre = size*size/2 + size/2
			for i := range size * size {
				if i == centre {
					continue
				}
				for j, pixels := range frames {
					halo[j] += int(pixels[i*4])
				}
				if frames[2][i*4] != frames[3][i*4] {
					t.Fatalf("unbounded halo at %d", i)
				}
			}
			t.Logf("halo %v centre %d", halo, frames[3][centre*4])
			if frames[3][centre*4] < 240 || halo[0] == 0 || halo[1] <= halo[0] || halo[2] <= halo[1] {
				t.Fatal("expected a lit pixel and increasing bloom below the cap")
			}
		})
	}
}

// The centre of a smooth metal sphere is fully covered in both frames.
// Coverage AA alone cannot widen the reflection here.
func TestGoldenSpecularWidth(t *testing.T) {
	skipUnderRace(t)
	const size = 65
	for _, backend := range goldenBackends() {
		t.Run(string(backend), func(t *testing.T) {
			var peak [4]byte
			draw := func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
				mesh, err := r.CreateMesh(testscene.SphereMesh(24, 32))
				if err != nil {
					return err
				}
				white := mgl32.Vec4{1, 1, 1, 1}
				desc := gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .055}}
				mat, err := r.CreateMaterial(&desc)
				if err != nil {
					return err
				}
				p.Views[0] = gfx.View{Width: size, Height: size, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}
				p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: mgl32.Vec3{.001, .001, .001}}
				p.Environment = gfx.Environment{NoAO: true, NoBloom: true}
				p.Instances = []gfx.Instance{{Mesh: mesh, Material: mat, Transform: mgl32.Translate3D(0, 0, -4), Color: white}}
				for i := range 4 {
					if i >= 2 {
						// Same direction, but the last mip averages divergent normals.
						z := byte(255)
						if i == 3 {
							z = 224
						}
						tex, err := r.UploadTexture(&gfx.TextureData{Width: 1, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{128, 128, z, 255}}})
						if err != nil {
							return err
						}
						desc.Textures.Normal = tex
						mat, err := r.CreateMaterial(&desc)
						if err != nil {
							return err
						}
						p.Instances[0].Material = mat
					}
					if i == 1 {
						if err := r.SetPreset("Default"); err != nil {
							return err
						}
						if err := r.PrewarmBuiltins(); err != nil {
							return err
						}
					}
					p.Revision++
					if err := headless.RenderSettled(r, p, img.Pix); err != nil {
						return err
					}
					peak[i] = img.Pix[(size*size/2)*4]
				}
				return nil
			}
			renderGolden(t, backend, goldenCase{scene: "cubes", width: size, height: size, render: draw})
			t.Logf("specular peak %v", peak)
			if absInt(int(peak[1])-int(peak[2])) > 15 || peak[3] >= peak[2]/2 {
				t.Fatal("normal mip variance did not widen the highlight")
			}
			if peak[0] < 245 || peak[1] == 0 || peak[1] > 225 {
				t.Fatal("expected a lower filtered peak")
			}
		})
	}
}
