package roomview

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/assets"
	"github.com/trogonengine/trogon/plugins/render"
	"github.com/trogonengine/trogon/plugins/render/null"
	"github.com/trogonengine/trogon/plugins/scenerender"
	worldplugin "github.com/trogonengine/trogon/plugins/world"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type trimHost struct {
	core.BasePlugin
	view View
	sim  *session.Session
	err  error
}

func (*trimHost) ID() string { return "test.entry.trim" }
func (h *trimHost) Build(a *core.App) error {
	return InstallPresentation(a, func() (*View, *session.Session) { return &h.view, h.sim }, func(err error) { h.err = err })
}

func TestEntryTrimPacket(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	src := assets.NewMemSource()
	for _, mesh := range testscene.WaterworksAssets() {
		check(src.Put(mesh))
	}
	for _, streaming := range []bool{false, true} {
		start := session.New
		if streaming {
			start = session.NewStreaming
		}
		sim, err := start(42, settings.Defaults("en"))
		check(err)
		h := &trimHost{sim: sim}
		app := core.NewApp(worldplugin.New(), assets.NewPlugin(assets.Config{Source: src}), scenerender.New(scenerender.Config{Width: 320, Height: 180}), null.NewPlugin(null.Config{}), render.NewPlugin(render.Config{}), h)
		check(app.Start())
		w, err := app.CreateWorld(core.WorldConfig{Name: "trim", Mode: core.WorldEdit})
		check(err)
		st, _ := world.StoreOf(w)
		check(h.view.BuildSession(st, sim))
		pk := app.MustResource[*gfx.Packets]()
		// Extract through the same asset upload and publication path as the
		// game. Only a fully loaded cube can produce the entry probe.
		cubes := func() []gfx.Instance {
			t.Helper()
			deadline := time.Now().Add(10 * time.Second)
			for time.Now().Before(deadline) {
				check(app.FrameUpdate(time.Second / 60))
				check(h.err)
				p, ok := pk.Front()
				if !ok || len(p.Probes) == 0 {
					time.Sleep(time.Millisecond)
					continue
				}
				var cube gfx.MeshID
				for _, inst := range p.Instances {
					if inst.Entity == h.view.entry.door {
						cube = inst.Mesh
						break
					}
				}
				if cube == 0 {
					t.Fatal("missing cube")
				}
				var out []gfx.Instance
				for _, inst := range p.Instances {
					if inst.Mesh == cube {
						out = append(out, inst)
					}
				}
				// Despawning the hub can change ECS traversal order.
				slices.SortFunc(out, func(a, b gfx.Instance) int { return a.Entity.Compare(b.Entity) })
				// Log a portable digest, ignoring device-local mesh handles.
				hash := sha256.New()
				for _, inst := range out {
					inst.Mesh = 0
					check(binary.Write(hash, binary.LittleEndian, inst))
				}
				t.Logf("streaming=%t live=%d cubes=%d total instances=%d ordered cubes=%x", streaming, st.Len(), len(out), len(p.Instances), hash.Sum(nil))
				return out
			}
			t.Fatal("cube upload timeout")
			return nil
		}
		got := cubes()
		if streaming {
			check(h.view.syncPumps(st, true))
			if len(cubes()) <= len(got) {
				t.Fatal("pump hall not extracted")
			}
			check(h.view.syncPumps(st, false))
			if !slices.Equal(got, cubes()) {
				t.Fatal("room cycle changed the entry instances")
			}
		}
		// Recreate ordinary ECS proxies in place of the packet insertion.
		// Every ID, transform, colour, material and shadow mesh must match.
		parts := h.view.trim.parts
		h.view.trim.parts = nil
		if len(parts) != 67 {
			t.Fatal("wrong trim count", len(parts))
		}
		cube := testscene.MeshGUID(testscene.ShapeCube).UUID()
		for _, part := range parts {
			e, err := st.Spawn(part.Entity)
			check(err)
			raw, err := st.Add(e, world.TransformComponentID)
			check(err)
			tr := world.IdentityTransform()
			m := part.Transform
			tr.Position = m.Col(3).Vec3()
			tr.Scale = point{m[0], m[5], m[10]}
			*raw.(*world.Transform) = tr
			raw, err = st.Add(e, gfx.MeshInstanceComponentID)
			check(err)
			*raw.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: cube, Color: part.Color}
		}
		if !slices.Equal(got, cubes()) {
			t.Fatal("packet differs from individual ECS proxies")
		}
		h.view.Close()
		check(app.Shutdown())
		check(sim.Close())
	}
}

func TestEntryTrimReuse(t *testing.T) {
	var trim entryTrim
	n := trim.build(21, point{}, point{}, point{}, point{})
	var p gfx.FramePacket
	trim.insert(&p)
	if len(p.Instances) != 0 {
		t.Fatal("published trim before upload")
	}
	p.Instances = make([]gfx.Instance, 1, n+2)
	p.Instances[0] = gfx.Instance{Entity: testscene.EntityID(21), Mesh: 7}
	trim.insert(&p)
	first := p.Instances[1]
	if first.Mesh != 7 || first.Entity != testscene.EntityID(22) || p.Instances[n].Entity != testscene.EntityID(21+n) {
		t.Fatal("unstable identity")
	}
	// Replacing the device can give the same cube a different handle.
	p.Instances = p.Instances[:1]
	p.Instances[0].Mesh = 13
	trim.insert(&p)
	for _, inst := range p.Instances[1:] {
		if inst.Mesh != 13 {
			t.Fatal("stale upload")
		}
	}
	if a := testing.AllocsPerRun(200, func() {
		p.Instances = p.Instances[:2]
		p.Instances[1] = gfx.Instance{Mesh: 17}
		trim.insert(&p)
	}); a != 0 || len(p.Instances) != n+2 || p.Instances[n+1].Mesh != 17 {
		t.Fatal("packet reuse", a, len(p.Instances))
	}
}
