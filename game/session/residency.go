//god3:sim

package session

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// Only absent rooms have entries. Published slices are immutable so an
// earlier checkpoint can keep them even after the next activation.
type dormantRooms struct{ fields []roomField }
type roomField struct {
	room, entity uuid.UUID
	component    core.ComponentID
	field        core.FieldID
	value        core.Value
}

func (s *Session) bindRooms() {
	s.w.SetCheckpointResource[*dormantRooms](&s.dormant, func() (func() error, error) {
		saved := s.dormant
		return func() error { s.dormant = saved; return nil }, nil
	})
}

func (d dormantRooms) hash(h *core.StateHasher) {
	if len(d.fields) == 0 {
		return
	}
	h.String("waterworks.dormant")
	h.Uint64(uint64(len(d.fields)))
	for _, v := range d.fields {
		h.UUID(v.room)
		h.UUID(v.entity)
		h.Uint32(uint32(v.component))
		h.Uint32(uint32(v.field))
		if v.field != 0 {
			h.Value(v.value)
		}
	}
}

// Scene files cannot supply runtime fields. Use the component's registered
// default for the baseline, never the zero value of its Go representation.
func captureBodies(st world.Store, blocks []Block) ([]roomField, error) {
	var out []roomField
	types := st.Types()
	seen := make(map[uuid.UUID]bool, len(blocks))
	for _, b := range blocks {
		if seen[b.ID] {
			return nil, fmt.Errorf("room %s: repeated body %s", b.Room, b.ID)
		}
		seen[b.ID] = true
		e, ok := st.Lookup(b.ID)
		if !ok {
			return nil, fmt.Errorf("room %s: missing body %s", b.Room, b.ID)
		}
		for i := range types.Len() {
			ct := types.At(i)
			if !ct.Stored(core.Runtime.Mask()) {
				continue
			}
			p := st.Get(e, ct.ID())
			if p == nil {
				continue
			}
			if len(ct.Schema().Fields) == 0 {
				continue
			}
			start := len(out)
			defaults := ct.New()
			for _, f := range ct.Schema().Fields {
				if f.Class != core.Runtime {
					continue
				}
				v, ok := ct.GetField(p, f.ID)
				base, valid := ct.GetField(defaults, f.ID)
				if !ok || !valid {
					return nil, fmt.Errorf("missing field %s.%s", ct.Name(), f.Name)
				}
				if v != base {
					out = append(out, roomField{b.Room, b.ID, ct.ID(), f.ID, v})
				}
			}
			// A runtime component attached after scene creation can be
			// present with all its fields at default. Zero is not a field ID.
			if len(out) == start {
				out = append(out, roomField{room: b.Room, entity: b.ID, component: ct.ID()})
			}
		}
	}
	return out, nil
}

func (s *Session) releaseBodies(blocks []Block) error {
	st := s.objects()
	fields, err := captureBodies(st, blocks)
	if err != nil {
		return err
	}
	for _, b := range blocks {
		e, _ := st.Lookup(b.ID)
		if err := st.Destroy(e); err != nil {
			return err
		}
	}
	if len(fields) > 0 {
		fields = append(fields, s.dormant.fields...)
		slices.SortStableFunc(fields, func(a, b roomField) int {
			if n := a.room.Compare(b.room); n != 0 {
				return n
			}
			return a.entity.Compare(b.entity)
		})
		s.dormant.fields = fields
	}
	return nil
}

// Rebind by both identities, never by store index. Consume the deltas
// only after all writes succeed. The caller rolls back new bodies on error.
func (d *dormantRooms) apply(st world.Store, blocks []Block) error {
	if len(d.fields) == 0 {
		return nil
	}
	owners := make(map[uuid.UUID]uuid.UUID, len(blocks))
	for _, b := range blocks {
		owners[b.ID] = b.Room
	}
	var rest []roomField
	for _, v := range d.fields {
		if scene, ok := owners[v.entity]; !ok || scene != v.room {
			rest = append(rest, v)
			continue
		}
		e, ok := st.Lookup(v.entity)
		ct, known := st.Types().ByID(v.component)
		if !ok || !known {
			return fmt.Errorf("cannot restore %s component %d", v.entity, v.component)
		}
		p := st.Get(e, v.component)
		if p == nil {
			var err error
			p, err = st.Add(e, v.component)
			if err != nil {
				return err
			}
		}
		if v.field == 0 {
			continue
		}
		if err := ct.SetField(p, v.field, v.value); err != nil {
			return err
		}
	}
	d.fields = rest
	return nil
}
