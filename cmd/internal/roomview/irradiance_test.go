package roomview

import (
	"bytes"
	"os"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type presetRenderer struct {
	gfx.Renderer
	preset string
}

func (r *presetRenderer) Preset() string { return r.preset }

func TestIrradiancePresets(t *testing.T) {
	sim, err := session.New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	var v View
	if err := v.Build(displayStore(t), sim.Blocks()); err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	var p gfx.FramePacket
	p.Environment.Bloom = .25
	r := &presetRenderer{}
	// Changing quality or walking across a threshold must replace a
	// previous selection, even if a caller reuses the same packet.
	positions := []struct {
		feet point
		room int
	}{
		{point{0, 0, -4}, 1}, {point{0, 0, -4.01}, 2}, {point{0, -4.5, -24.4}, 2}, {point{0, -4.5, -24.41}, 3},
		{point{6, -4.5, -44.5}, 0}, {point{-15, -4.5, -30}, 0}, {point{18, -4.5, -27}, 0}, {point{-10, -1.5, -55}, 0},
	}
	for _, pos := range positions {
		for _, name := range []string{"", "Default", "Low", "High", "Low", "Default"} {
			r.preset = name
			v.irradiance(&p, r, pos.feet)
			want := roomgi.Volume(pos.room)
			if name == "Low" {
				want = nil
			}
			if p.Environment.Irradiance != want || p.Environment.Bloom != .25 {
				t.Fatalf("preset %q at %v: got %p, want %p", name, pos.feet, p.Environment.Irradiance, want)
			}
		}
	}
	if n := testing.AllocsPerRun(100, func() {
		for _, pos := range positions {
			v.irradiance(&p, r, pos.feet)
		}
	}); n != 0 {
		t.Fatalf("allocated %v times during room changes", n)
	}
}

func TestIrradianceRooms(t *testing.T) {
	for _, tc := range []struct {
		route     string
		streaming bool
		want      []int
	}{
		{"store", true, []int{1, 2, 3, 0, 3}},
		{"maps", false, []int{1, 2, 3, 0, 3, 0, 3, 0}},
	} {
		t.Run(tc.route, func(t *testing.T) {
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			f, err := os.Open("../../../testdata/scenarios/refgame/" + tc.route + ".json")
			check(err)
			defer f.Close()
			sc, err := autopilot.Parse(f)
			check(err)
			start := session.New
			if tc.streaming {
				start = session.NewStreaming
			}
			sim, err := start(sc.Seed, settings.Defaults("en"))
			check(err)
			defer sim.Close()
			st := displayStore(t)
			var v View
			defer v.Close()
			check(v.BuildSession(st, sim))
			r := &presetRenderer{preset: "Default"}
			var p gfx.FramePacket
			if tc.streaming {
				for _, pos := range []point{{0, -1, -14}, {0, -4.5, -31}} {
					v.irradiance(&p, r, pos)
					if p.Environment.Irradiance != nil {
						t.Fatal("unloaded geometry received a volume")
					}
				}
			}
			var changes []int
			pilot := autopilot.Offline(sim, func(frame session.Frame) error {
				if err := sim.Step(frame); err != nil {
					return err
				}
				if tc.streaming {
					check(v.syncPumps(st, v.hub.needed(sim)))
					check(v.syncSluice(st, sim.Blocks()))
				}
				v.irradiance(&p, r, sim.Position())
				room := 0
				if vol := p.Environment.Irradiance; vol != nil {
					for i := 1; i <= 3; i++ {
						if vol == roomgi.Volume(i) {
							room = i
							break
						}
					}
					if room == 0 || len(vol.SH) == 0 {
						t.Fatal("unexpected volume", vol.Res)
					}
				}
				if len(changes) == 0 || changes[len(changes)-1] != room {
					changes = append(changes, room)
				}
				return nil
			})
			check(pilot.Run(sc, false))
			t.Log("ticks", sim.Tick(), "volumes", changes)
			if !slices.Equal(changes, tc.want) {
				t.Fatalf("expected %v", tc.want)
			}
		})
	}
}

// The game and Play have different scene-loading paths. A point lamp in
// the shipped bake needs exactly one live light, and Play must still use
// unsaved edits for the direct contribution.
func TestIrradiancePlayEntry(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	sim, err := session.New(42, settings.Defaults("en"))
	check(err)
	defer sim.Close()
	lightID := uuid.MustParse("31a844bb-29be-4ab0-af35-c0f8c6373365")
	lamp := func(st world.Store) gfx.SceneLight {
		t.Helper()
		obj, ok := st.Lookup(lightID)
		if !ok {
			t.Fatal("missing authored entry lamp")
		}
		if p := st.Get(obj, world.TransformComponentID).(*world.Transform).Position; p != (point{-3, 1.2, 2.5}) {
			t.Fatal("wrong lamp position", p)
		}
		return *st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight)
	}
	var game View
	defer game.Close()
	st := displayStore(t)
	check(game.BuildSession(st, sim))
	direct := lamp(st)
	if direct.Intensity != 1.5 || direct.Range != 2.5 {
		t.Fatal("wrong direct light", direct)
	}
	sources, err := rooms.Sources()
	check(err)
	for _, edit := range []bool{false, true} {
		var play View
		ps := displayStore(t)
		check(play.Build(ps, sim.Blocks()))
		if _, ok := ps.Lookup(lightID); ok {
			t.Fatal("Play added the shipped lamp before applying the editor snapshot")
		}
		want := direct
		if edit {
			sources.Scenes[0] = bytes.Replace(sources.Scenes[0], []byte(`"intensity": 1.5`), []byte(`"intensity": 3.5`), 1)
			want.Intensity = 3.5
		}
		check(play.ApplyLights(ps, sources))
		if got := lamp(ps); got != want || lamp(st) != direct {
			t.Fatal("lamp crossed between Play and gameplay", got, want)
		}
		// The committed bake stays in use until the next offline bake.
		var packet gfx.FramePacket
		play.irradiance(&packet, &presetRenderer{}, sim.Position())
		if packet.Environment.Irradiance != roomgi.Volume(1) {
			t.Fatal("missing entry bake in Play")
		}
		play.Close()
	}
}
