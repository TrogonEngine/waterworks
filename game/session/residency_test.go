package session

import (
	"fmt"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/settings"
)

// Reload the authored room bodies at a completed tick. Route tests use
// this forced boundary even for rooms kept visible by normal streaming.
func (s *Session) CycleBodiesForTest(name string) (int, error) {
	bundle, err := rooms.Sources()
	if err != nil {
		return 0, err
	}
	for i, id := range bundle.SceneIDs {
		file := "waterworks.scene"
		if i > 0 {
			file = bundle.RoomFiles[i-1]
		}
		if file != name+".scene" {
			continue
		}
		bundle.SceneIDs, bundle.Scenes = []uuid.UUID{id}, bundle.Scenes[i:i+1]
		blocks, err := DecodeBlocks(bundle)
		if err != nil {
			return 0, err
		}
		if len(blocks) == 0 {
			return 0, fmt.Errorf("empty %s", file)
		}
		if err := s.releaseBodies(blocks); err != nil {
			return 0, err
		}
		for _, b := range blocks {
			if _, ok := s.objects().Lookup(b.ID); ok {
				return 0, fmt.Errorf("body still present %s", b.ID)
			}
		}
		if err := s.installBodies(blocks); err != nil {
			return 0, err
		}
		s.objects().Propagate()
		return len(blocks), nil
	}
	return 0, fmt.Errorf("unknown room %s", name)
}

func TestUnloadKeepsRuntimeState(t *testing.T) {
	s, err := NewStreaming(42, settings.Defaults("en"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(err)
	defer func() { must(s.Close()) }()
	load := func() {
		s.sluice.phase = loadWaiting
		req, ok := s.PendingRoom()
		if !ok {
			t.Fatal("no request")
		}
		room, err := req.Prepare()
		must(err)
		must(s.StageRoom(room))
		must(s.transition(Frame{Command: ActivateSluice}))
	}
	load()
	st := s.objects()
	b := s.blocks[s.sluice.base]
	e, _ := st.Lookup(b.ID)
	// Static geometry normally has no runtime fields. Attach a real physics
	// component to exercise all three, plus an authored field that must reset.
	raw, err := st.Add(e, physics.CharacterBodyComponentID)
	must(err)
	body := raw.(*physics.CharacterBody)
	body.Velocity = mgl32.Vec3{3, -2, 1}
	body.OnFloor = true
	body.FloorNormal = mgl32.Vec3{0, 1, 0}
	body.Height = 11
	hash := func() uint64 {
		h := core.NewStateHasher(0)
		for _, block := range s.blocks[s.sluice.base:] {
			e, ok := st.Lookup(block.ID)
			if !ok {
				t.Fatal("body missing")
			}
			for i := range st.Types().Len() {
				ct := st.Types().At(i)
				if v := st.Get(e, ct.ID()); v != nil {
					for _, f := range ct.Schema().Fields {
						if f.Class == core.Runtime {
							x, ok := ct.GetField(v, f.ID)
							if !ok {
								t.Fatal("unreadable field", f.Name)
							}
							h.UUID(block.ID)
							h.Uint32(uint32(ct.ID()))
							h.Uint32(uint32(f.ID))
							h.Value(x)
						}
					}
				}
			}
		}
		return h.Sum64()
	}
	before := hash()
	must(s.unloadSluice())
	if st.Alive(e) || len(s.dormant.fields) != 3 {
		t.Fatal("invalid teardown", s.dormant)
	}
	cp, err := s.Checkpoint()
	must(err)
	parked := s.Hash()
	for cycle := range 2 {
		if cycle > 0 {
			must(s.Restore(cp))
			if s.Hash() != parked {
				t.Fatal("checkpoint lost dormant state")
			}
		}
		load()
		if hash() != before || len(s.dormant.fields) != 0 {
			t.Fatal("runtime mismatch on load", cycle)
		}
		restored, _ := st.Lookup(b.ID)
		if st.Get(restored, physics.CharacterBodyComponentID).(*physics.CharacterBody).Height == 11 {
			t.Fatal("authored override leaked")
		}
		must(s.unloadSluice())
	}
	t.Logf("scene=%s entity=%s runtime=%016x", b.Room, b.ID, before)
}

func TestReleasePreflight(t *testing.T) {
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first := s.blocks[0]
	absent := first
	absent.ID = uuid.UUID{}
	if s.releaseBodies([]Block{first, absent}) == nil {
		t.Fatal("accepted missing body")
	}
	if s.releaseBodies([]Block{first, first}) == nil {
		t.Fatal("accepted duplicate body")
	}
	if _, ok := s.objects().Lookup(first.ID); !ok {
		t.Fatal("partially destroyed room")
	}
}

func TestDormantOwnershipAndRetry(t *testing.T) {
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st := s.objects()
	blocks := s.blocks[:2]
	a, b := blocks[0], blocks[1]
	for _, block := range blocks {
		e, _ := st.Lookup(block.ID)
		raw, err := st.Add(e, physics.CharacterBodyComponentID)
		if err != nil {
			t.Fatal(err)
		}
		if block.ID == b.ID {
			raw.(*physics.CharacterBody).OnFloor = true
		}
	}
	if err := s.releaseBodies(blocks); err != nil {
		t.Fatal(err)
	}
	if len(s.dormant.fields) != 2 {
		t.Fatal(s.dormant.fields)
	}
	saved := s.Hash()
	// A duplicate on the second spawn must roll back the first.
	if s.installBodies([]Block{a, a}) == nil || s.Hash() != saved {
		t.Fatal("failed activation changed state")
	}
	if _, ok := st.Lookup(a.ID); ok {
		t.Fatal("partial activation")
	}
	// An entity with the same UUID in a different scene must not consume
	// the original room's fields.
	other := b
	other.Room = uuid.MustParse(pumpsGUID)
	if other.Room == b.Room {
		t.Fatal("fixture already in pumps")
	}
	if err := s.installBodies([]Block{other}); err != nil {
		t.Fatal(err)
	}
	e, _ := st.Lookup(b.ID)
	if st.Has(e, physics.CharacterBodyComponentID) || len(s.dormant.fields) != 2 {
		t.Fatal("cross-scene restore")
	}
	if err := s.releaseBodies([]Block{other}); err != nil {
		t.Fatal(err)
	}
	if err := s.installBodies([]Block{b, a}); err != nil {
		t.Fatal(err)
	}
	for _, block := range blocks {
		e, _ := st.Lookup(block.ID)
		body, ok := st.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody)
		if !ok || body.OnFloor != (block.ID == b.ID) {
			t.Fatal("lost runtime component", block.ID)
		}
	}
	if len(s.dormant.fields) != 0 {
		t.Fatal("deltas were not consumed")
	}
}
