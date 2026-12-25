package roomview

import (
	"image"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/null"
	"github.com/trogonengine/waterworks/game/mapart"
)

func TestMapVisibleRegion(t *testing.T) {
	view := gfx.View{Proj: mgl32.Ident4(), View: mgl32.Ident4()}
	for _, c := range []struct {
		model mgl32.Mat4
		want  image.Rectangle
	}{
		{mgl32.Ident4(), image.Rect(0, 0, 4096, 4096)},
		{mgl32.Translate3D(1, 1, 0), image.Rect(0, 2048, 2048, 4096)},
		{mgl32.Translate3D(0, 0, -1), image.Rectangle{}},
		{mgl32.Translate3D(3, 0, 0), image.Rectangle{}},
		{mgl32.Scale3D(4, 4, 1), image.Rect(1536, 1536, 2560, 2560)},
	} {
		if got := visibleMap(view, c.model, 4096); got != c.want {
			t.Errorf("got %v, want %v", got, c.want)
		}
	}
}

func TestMapStreamingAndLiveReplacement(t *testing.T) {
	d := null.New(null.Config{Features: gfx.FeatureTextureCompressionBC, Lag: 2})
	defer d.Close()
	r, err := render.New(d, render.Config{VirtualTextures: true, VRAMBudget: 1 << 30, ShadowSize: 64, ProbeSize: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var m mapTextures
	defer m.close()
	load := func(virtual bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for {
			if err := m.step(r); err != nil {
				t.Fatal(err)
			}
			if m.ready && m.uploads == nil && m.virtual == virtual {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("timed out loading maps")
			}
			time.Sleep(time.Millisecond)
		}
		for i, id := range m.materials {
			wantVirtual := virtual && (i == mapart.Pumps || i == mapart.Valley)
			if id == 0 || (m.pages[i].binding != nil) != wantVirtual || (m.textures[i].BaseColor == 0) != wantVirtual {
				t.Fatalf("sheet %d, material %d, want virtual %t", i, id, wantVirtual)
			}
		}
	}
	load(true)
	before, normals := m.materials, m.textures
	page := &m.pages[mapart.Pumps]
	if page.size != 4096 {
		t.Fatal("expected original art resolution", page.size)
	}
	views := []gfx.View{{Proj: mgl32.Ident4(), View: mgl32.Ident4()}}
	model := mgl32.Scale3D(8, 8, 1)
	for range 4 {
		if err := page.stream(views, model); err != nil {
			t.Fatal(err)
		}
	}
	stats, err := page.cache.Update(visibleMap(views[0], model, page.size), 0, 0)
	if err != nil || stats.Pending != 0 || stats.Mip != 0 || stats.Resident != 17 {
		t.Fatal("zoomed viewport did not reach full resolution", stats, err)
	}
	for _, virtual := range []bool{false, true} {
		if err := r.SetGraphicsFeatures(false, false, virtual); err != nil {
			t.Fatal(err)
		}
		load(virtual)
		if m.materials[mapart.Great] != before[mapart.Great] || m.materials[mapart.Floor] != before[mapart.Floor] || m.materials[mapart.Pumps] == before[mapart.Pumps] || m.textures[mapart.Pumps].Normal != normals[mapart.Pumps].Normal {
			t.Fatal("expected replacement of eligible albedo maps only")
		}
		before = m.materials
	}
}
