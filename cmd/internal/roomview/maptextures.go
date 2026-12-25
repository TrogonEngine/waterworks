package roomview

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/virtualtexture"
	"github.com/trogonengine/waterworks/game/mapart"
	"github.com/trogonengine/waterworks/game/session"
)

type mapUpload struct {
	layer mapart.Layer
	data  gfx.TextureData
	pages mapPages
	err   error
}

type mapTextures struct {
	renderer  gfx.Renderer
	tasks     *core.TaskGroup
	uploads   <-chan mapUpload
	textures  [mapart.Count]gfx.MaterialTextures
	materials [mapart.Count]gfx.MaterialID
	mesh      gfx.MeshID
	probe     gfx.ProbeID
	ready     bool
	first     [9]uint32
	virtual   bool
	pages     [mapart.Count]mapPages
}

func (m *mapTextures) close() {
	if m.tasks != nil {
		_ = m.tasks.Shutdown(2 * time.Second)
	}
	if m.renderer != nil {
		for i, mat := range m.materials {
			if binding := m.pages[i].binding; binding != nil {
				_ = binding.Close()
			} else if mat != 0 {
				_ = m.renderer.DestroyMaterial(mat)
			}
			t := m.textures[i]
			for _, id := range [...]gfx.TextureID{t.BaseColor, t.Normal, t.MetallicRoughness} {
				if id != 0 {
					_ = m.renderer.DestroyTexture(id)
				}
			}
		}
		if m.probe != 0 {
			_ = m.renderer.DestroyProbe(m.probe)
		}
		if m.mesh != 0 {
			_ = m.renderer.DestroyMesh(m.mesh)
		}
	}
	*m = mapTextures{}
}

// Leave half the budget for shadows, targets, probes and other rooms, and
// a part of what is free now for buffers that still grow: those cannot give
// anything up later. The renderer's own budget and the device's heap are two
// limits: only the heap also holds what other processes use, and it can be far
// larger than the budget. A heap budget of zero is one the device does not
// report.
// Drop the largest remaining level first, accounting for the expanded
// RGBA8 footprint on adapters that cannot sample BC blocks.
func mapLevels(mem gfx.MemoryStats, heapBudget, heapUsage uint64, compressed bool) ([9]uint32, error) {
	var first [9]uint32
	budget := mem.Budget
	if budget == 0 {
		budget = 1 << 30
	}
	layers := mapart.Layers()
	var total uint64
	var sizes [9][16]uint64
	for i, l := range layers {
		f := l.Format
		if !compressed {
			f = gfx.FormatRGBA8Unorm
		}
		for j := range gfx.MipCount(l.Width, l.Height) {
			n := gfx.LevelBytes(f, l.Width, l.Height, j)
			sizes[i][j] = n
			total += n
		}
	}
	// Count decoded bytes too: an adopted window device can lack BC
	// even when the physical adapter advertises the feature.
	const textureLimit = 400 << 20
	free := func(budget, used uint64) uint64 {
		limit := budget - budget/16
		return limit - min(used, limit)
	}
	available := min(budget/2, free(budget, mem.Total), textureLimit-min(mem.Live[gfx.MemTexture], textureLimit))
	if heapBudget != 0 {
		available = min(available, free(heapBudget, heapUsage))
	}
	for total > available {
		best := -1
		for i, l := range layers {
			w, h := gfx.MipSize(l.Width, l.Height, first[i]+1)
			if w >= 4 && h >= 4 && (best < 0 || sizes[i][first[i]] > sizes[best][first[best]]) {
				best = i
			}
		}
		if best < 0 {
			return first, fmt.Errorf("map room: minimum texture set exceeds budget")
		}
		total -= sizes[best][first[best]]
		first[best]++
	}
	return first, nil
}

func readMap(ctx context.Context, z *zip.Reader, l mapart.Layer, first uint32) (gfx.TextureData, error) {
	w, h := gfx.MipSize(l.Width, l.Height, first)
	d := gfx.TextureData{Width: w, Height: h, Label: "maps." + l.Name, Format: l.Format, OmittedMips: first}
	for j := first; j < gfx.MipCount(l.Width, l.Height); j++ {
		if err := ctx.Err(); err != nil {
			return d, err
		}
		f, err := z.Open(l.Path(j))
		if err != nil {
			return d, err
		}
		size := gfx.LevelBytes(l.Format, l.Width, l.Height, j)
		// Read past the last byte to force ZIP CRC validation, with a
		// fixed allocation even for the 32 MiB top level.
		b := make([]byte, size+1)
		n, err := io.ReadFull(f, b)
		closeErr := f.Close()
		if err != nil && err != io.ErrUnexpectedEOF {
			return d, err
		}
		if closeErr != nil {
			return d, closeErr
		}
		if uint64(n) != size {
			return d, fmt.Errorf("invalid level %s", l.Path(j))
		}
		d.Mips = append(d.Mips, b[:n])
	}
	return d, nil
}

func (m *mapTextures) begin(r gfx.Renderer, virtual bool) error {
	if !m.ready {
		s := r.Stats()
		first, err := mapLevels(s.Memory, s.Device.HeapBudget, s.Device.HeapUsage, r.Caps().Features.Has(gfx.FeatureTextureCompressionBC))
		if err != nil {
			return err
		}
		m.first = first
		m.renderer = r
	}
	first, refresh := m.first, m.ready
	m.virtual = virtual
	pending := make(chan mapUpload, 1)
	m.uploads = pending
	m.tasks = core.NewTaskGroup(context.Background(), "roomview.maps", nil)
	return m.tasks.Go("read", func(ctx context.Context) error {
		defer close(pending)
		z, err := zip.NewReader(bytes.NewReader(mapArchive), int64(len(mapArchive)))
		if err != nil {
			pending <- mapUpload{err: err}
			return nil
		}
		for i, l := range mapart.Layers() {
			eligible := pageable(l, first[i])
			if refresh && !eligible {
				continue
			}
			d, err := readMap(ctx, z, l, first[i])
			u := mapUpload{layer: l, data: d}
			if err == nil && virtual && eligible {
				u.pages.size = int(d.Width)
				u.pages.cache, err = virtualtexture.FromTexture(&d, mapTile, mapSide)
			}
			u.err = err
			select {
			case <-ctx.Done():
				return nil
			case pending <- u:
			}
			if err != nil {
				return nil
			}
		}
		return nil
	})
}

func (m *mapTextures) finish() error {
	// Local +Z faces the room, +X follows increasing U and -Y follows V.
	mesh, err := m.renderer.CreateMesh(&gfx.MeshData{Label: "maps.sheet", Format: gfx.MeshPosNormalUVTangent,
		Vertices: []float32{
			-1, -1, 0, 0, 0, 1, 0, 1, 1, 0, 0, -1,
			1, -1, 0, 0, 0, 1, 1, 1, 1, 0, 0, -1,
			1, 1, 0, 0, 0, 1, 1, 0, 1, 0, 0, -1,
			-1, 1, 0, 0, 0, 1, 0, 0, 1, 0, 0, -1,
		}, Indices: []uint32{0, 1, 2, 0, 2, 3}})
	if err != nil {
		return err
	}
	m.mesh = mesh
	for i, t := range m.textures {
		if err := m.bind(i, t, m.pages[i]); err != nil {
			return err
		}
	}
	m.ready = true
	return nil
}

// During live changes keep the old sheet visible until the replacement
// material and its pinned fallback are both ready. Normal maps stay resident.
func (m *mapTextures) bind(i int, t gfx.MaterialTextures, pages mapPages) error {
	params := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: .72}
	if i == mapart.Floor {
		params.Roughness = 1
		params.Metallic = 1
	}
	if (t.BaseColor == 0 && pages.cache == nil) || t.Normal == 0 {
		return fmt.Errorf("map room: incomplete sheet %d", i)
	}
	desc := gfx.MaterialDesc{Label: fmt.Sprintf("maps.%d", i), Params: params, Textures: t, NormalXY: true, NoCastShadows: true}
	var mat gfx.MaterialID
	var err error
	if pages.cache != nil {
		pages.binding, err = pages.cache.BindPBR(m.renderer, desc)
		if err == nil {
			mat = pages.binding.Material()
		}
	} else {
		mat, err = m.renderer.CreateMaterial(&desc)
	}
	if err != nil {
		return err
	}
	if prev := m.pages[i].binding; prev != nil {
		_ = prev.Close()
	} else if old := m.materials[i]; old != 0 {
		_ = m.renderer.DestroyMaterial(old)
		_ = m.renderer.DestroyTexture(m.textures[i].BaseColor)
	}
	m.textures[i], m.materials[i], m.pages[i] = t, mat, pages
	return nil
}

// Unpack off the render thread and upload at most one layer per frame.
// Publish all sheets together so there is never a partially bound material.
func (m *mapTextures) step(r gfx.Renderer) error {
	if m.renderer != nil && m.renderer != r {
		m.close()
	}
	if m.uploads == nil {
		var virtual bool
		if ctrl, ok := r.(interface {
			GraphicsFeatures() (bool, bool, bool)
			RegisterVirtualTextures() error
		}); ok {
			_, _, virtual = ctrl.GraphicsFeatures()
			if virtual && !m.virtual {
				if err := ctrl.RegisterVirtualTextures(); err != nil {
					return err
				}
			}
		}
		if m.ready && virtual == m.virtual {
			return nil
		}
		return m.begin(r, virtual)
	}
	select {
	case u, ok := <-m.uploads:
		if !ok {
			m.uploads = nil
			if err := m.tasks.Shutdown(2 * time.Second); err != nil {
				return err
			}
			m.tasks = nil
			if m.ready {
				return nil
			}
			return m.finish()
		}
		if u.err != nil {
			return u.err
		}
		var id gfx.TextureID
		if u.pages.cache == nil {
			var err error
			id, err = r.UploadTexture(&u.data)
			if err != nil {
				return err
			}
		}
		i := u.layer.Surface
		if m.ready {
			t := m.textures[i]
			t.BaseColor = id
			err := m.bind(i, t, u.pages)
			if err != nil && id != 0 {
				_ = r.DestroyTexture(id)
			}
			return err
		}
		t := &m.textures[i]
		switch u.layer.Format {
		case gfx.FormatBC7RGBAUnormSRGB:
			t.BaseColor = id
			m.pages[i] = u.pages
		case gfx.FormatBC5RGUnorm:
			t.Normal = id
		default:
			t.MetallicRoughness = id
			t.Occlusion = id
		}
	default:
	}
	return nil
}

func (m *mapView) near(pos point) bool {
	d := pos.Sub(m.plan)
	return m.enabled && mapArchive != nil && d.LenSqr() < 25*25
}

func (m *mapView) draw(p *gfx.FramePacket, r gfx.Renderer, pos point) error {
	a := &m.art
	if !m.near(pos) {
		if a.renderer != nil && pos.Sub(m.plan).LenSqr() > 28*28 {
			a.close()
		}
		return nil
	}
	// Wait for the first view allocation before fitting the map set.
	if a.renderer == nil && r.Stats().Frames == 0 {
		return nil
	}
	if err := a.step(r); err != nil {
		a.close()
		return err
	}
	if a.ready {
		if floor := m.sheets[mapart.Floor]; floor != (mgl32.Mat4{}) {
			if a.probe == 0 {
				id, err := r.CreateProbe("maps.mosaic")
				if err != nil {
					a.close()
					return err
				}
				a.probe = id
			}
			// Use the authored floor, including its translation in Play.
			centre := floor.Col(3).Vec3().Add(point{0, 3, 0})
			extent := point{floor.Col(0).Vec3().Len() + .1, 3.2, floor.Col(1).Vec3().Len() + .1}
			p.Probes = append(p.Probes, gfx.ProbePlacement{Probe: a.probe, Position: centre, BoxMin: centre.Sub(extent), BoxMax: centre.Add(extent)})
		}
		for i, tr := range m.sheets {
			if tr != (mgl32.Mat4{}) {
				if pages := &a.pages[i]; pages.binding != nil {
					if err := pages.stream(p.Views, tr); err != nil {
						return err
					}
				}
				p.Instances = append(p.Instances, gfx.Instance{Mesh: a.mesh, Material: a.materials[i], Transform: tr, Color: mgl32.Vec4{1, 1, 1, 1}})
			}
		}
	}
	return nil
}

func (m *mapView) sheet(b session.Block) {
	var index int
	s := b.Size.Mul(.5)
	x, y, z := point{1, 0, 0}, point{0, 1, 0}, point{0, 0, 1}
	switch b.Name {
	case "great map":
		index = mapart.Great
	case "pump plan":
		index = mapart.Pumps
		x, z = z.Mul(-1), x
		s[0], s[2] = s[2], s[0]
	case "valley plan":
		index = mapart.Valley
		x, z = z, x.Mul(-1)
		s[0], s[2] = s[2], s[0]
	case "map floor":
		index = mapart.Floor
		y, z = z.Mul(-1), y
		s[1], s[2] = s[2], s[1]
	default:
		return
	}
	tr := mgl32.Ident4()
	tr.SetCol(0, b.Rotation.Rotate(x).Mul(s[0]).Vec4(0))
	tr.SetCol(1, b.Rotation.Rotate(y).Mul(s[1]).Vec4(0))
	tr.SetCol(2, b.Rotation.Rotate(z).Vec4(0))
	tr.SetCol(3, b.Center.Add(b.Rotation.Rotate(z).Mul(s[2]+.006)).Vec4(1))
	m.sheets[index] = tr
}

// PrepareMaps runs the same staging queue without presenting intermediate
// frames. Offline software captures can take seconds per discarded frame.
func (v *View) PrepareMaps(ctx context.Context, r gfx.Renderer, s *session.Session) error {
	if !v.maps.near(s.Position()) {
		return nil
	}
	a := &v.maps.art
	for !a.ready {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.step(r); err != nil {
			return err
		}
		if !a.ready {
			time.Sleep(time.Millisecond)
		}
	}
	return nil
}
