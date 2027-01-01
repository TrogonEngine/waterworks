package roomview

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/render/testscene"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func roomEntityLimit(room int, source string, actual int) error {
	limit := [...]int{0, 30, 80, 1000}[room]
	if actual <= 0 || actual > limit {
		return fmt.Errorf("room %d %s: %d entities, expected 1..%d", room, source, actual, limit)
	}
	return nil
}

// §16.4 budgets local content in 1 and 2, and the loaded set in 3.
// Expand prefabs first so adding an instance cannot hide its contents.
func TestRoomEntityCounts(t *testing.T) {
	b, err := rooms.Sources()
	if err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile("../../../game/rooms/generated/room1.m3.scene")
	if err != nil {
		t.Fatal(err)
	}
	load := func(name string, src []byte) world.Store {
		t.Helper()
		st := displayStore(t)
		if src == nil {
			i := slices.Index(b.RoomFiles, name)
			if i < 0 {
				t.Fatal("missing additive room", name)
			}
			src = b.Scenes[i+1]
		}
		sc, err := world.ParseScene(src, st.Types(), world.SceneMigrations())
		if err != nil {
			t.Fatal(name, err)
		}
		flat, diags, err := world.Expand(sc, b.PrefabSource(st.Types()), st.Types())
		if err != nil || len(diags) != 0 {
			t.Fatal(name, err, diags)
		}
		if _, err := world.Instantiate(st, flat, core.ScenePersist); err != nil {
			t.Fatal(name, err)
		}
		if st.Len() != len(flat.Entities) || st.Len() == 0 {
			t.Fatal(name, st.Len(), len(flat.Entities))
		}
		t.Logf("%s authored, expanded and instantiated: %d", name, st.Len())
		return st
	}
	m3 := load("room1.m3.scene", entry)
	live := load("waterworks.scene", b.Scenes[0])
	stair := load("sluice.scene", nil)
	pumps := load("pumps.scene", nil)
	gallery := load("gallery.scene", nil)
	for _, err := range []error{
		roomEntityLimit(1, "M3 batch", m3.Len()),
		roomEntityLimit(1, "game scene", live.Len()),
		roomEntityLimit(2, "authored", stair.Len()),
		roomEntityLimit(3, "authored with rooms 2 and 4", pumps.Len()+stair.Len()+gallery.Len()),
	} {
		if err != nil {
			t.Error(err)
		}
	}

	// Add real ECS entities to independent copies, then repeat the same checks.
	for _, tc := range []struct {
		room              int
		st                world.Store
		neighbours, limit int
	}{
		{1, m3, 0, 30}, {2, stair, 0, 80}, {3, pumps, stair.Len() + gallery.Len(), 1000},
	} {
		for tc.st.Len()+tc.neighbours <= tc.limit {
			if _, err := tc.st.Spawn(testscene.EntityID(100000 + tc.st.Len())); err != nil {
				t.Fatal(err)
			}
		}
		err := roomEntityLimit(tc.room, "mutated", tc.st.Len()+tc.neighbours)
		if err == nil {
			t.Fatal("missed entity overflow", tc.room)
		}
		t.Log("rejected", err)
	}
}

func TestRoomPresentationCounts(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open("../../../testdata/scenarios/refgame/slice.json")
	check(err)
	defer f.Close()
	sc, err := autopilot.Parse(f)
	check(err)
	sim, err := session.NewStreaming(sc.Seed, settings.Defaults("en"))
	check(err)
	defer func() { check(sim.Close()) }()
	st := displayStore(t)
	var v View
	defer v.Close()
	check(v.BuildSession(st, sim))
	base := st.Len()
	check(autopilot.Offline(sim, sim.Step).Run(sc, false))
	if !sim.SluiceActive() || !sim.Hall().Pumps || !v.gallery.enabled {
		t.Fatal("expected rooms 2, 3 and 4")
	}
	check(v.syncSluice(st, sim.Blocks()))
	// The fuse has its own persistent proxy, outside the streamed tail.
	if !st.Alive(v.fuse) || len(v.sluice) == 0 {
		t.Fatal("missing fuse or stair")
	}
	added := st.Len() - base
	check(roomEntityLimit(2, "streamed proxies plus fuse", added+1))
	check(v.syncPumps(st, v.hub.needed(sim)))
	if !v.hub.active || len(v.hub.live) == 0 || !st.Alive(v.gallery.bulb[0][0]) {
		t.Fatal("missing hub or gallery")
	}
	t.Logf("entry total resident presentation=%d, stair increment=%d (%d meshes + %d lamp parts), fuse already resident, hub increment=%d, full presentation=%d", base, added, len(v.sluice), len(v.sluiceLights), len(v.hub.live), st.Len())
	check(roomEntityLimit(3, "all resident presentation including 2 and 4", st.Len()))

	// The M3 batch and the live presentation use different representations.
	// Build the actual entry trim without neighbouring room geometry.
	b, err := rooms.Sources()
	check(err)
	var entry []session.Block
	for _, block := range sim.Blocks() {
		if block.Room == b.SceneIDs[0] {
			entry = append(entry, block)
		}
	}
	solo := displayStore(t)
	var single View
	defer single.Close()
	check(single.build(solo, entry, true))
	check(single.applyLights(solo, [][]byte{rooms.Level()}))
	check(single.syncPumps(solo, false))
	var shared []world.Entity
	solo.Each([]core.ComponentID{gfx.SunComponentID}, func(e world.Entity) bool { shared = append(shared, e); return true })
	if len(shared) != 1 {
		t.Fatal("expected a single sun")
	}
	shared = append(shared, single.cam, single.fuse)
	for _, e := range shared {
		if !solo.Alive(e) {
			t.Fatal("missing shared proxy")
		}
	}
	local := solo.Len() - len(shared)
	countMeshes := func(s world.Store) int {
		n := 0
		s.Each([]core.ComponentID{gfx.MeshInstanceComponentID}, func(world.Entity) bool { n++; return true })
		return n
	}
	meshes := countMeshes(solo)
	t.Logf("entry-only presentation=%d including camera, sun, fuse and authored lamp; local entities=%d, collision blocks=%d, mesh proxies=%d, static instances=%d, total rigid instances=%d", solo.Len(), local, len(entry), meshes, len(single.trim.parts), meshes+len(single.trim.parts))
	check(roomEntityLimit(1, "local presentation", local))
	check(roomEntityLimit(1, "including shared proxies", solo.Len()))
	if len(single.trim.parts) != 67 || meshes+len(single.trim.parts) != 87 {
		t.Fatal("missing entry geometry", meshes, len(single.trim.parts))
	}
	// A real local entity above the limit must still fail.
	for solo.Len()-len(shared) <= 30 {
		_, err := solo.Spawn(testscene.EntityID(100000 + solo.Len()))
		check(err)
	}
	if roomEntityLimit(1, "mutated local presentation", solo.Len()-len(shared)) == nil {
		t.Fatal("missed local presentation overflow")
	}
}
