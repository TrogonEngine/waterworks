//god3:sim

package session

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/settings"
)

const (
	loadCold uint8 = iota
	loadWaiting
	loadActive
	loadFailed
	loadAway
)

type roomState struct {
	phase     uint8
	requested uint64
}
type sluiceLoad struct {
	roomState
	guid    uuid.UUID
	data    []byte
	staged  *PreparedRoom
	initial Checkpoint
	base    int
}

// NewStreaming defers the sluice's scene decode and collision bodies until
// the north door requests them. Content identity still covers the full level.
func NewStreaming(seed uint64, p settings.Preferences) (*Session, error) {
	b, err := rooms.Sources()
	if err != nil {
		return nil, err
	}
	l := new(sluiceLoad)
	s, err := newLevel(seed, p, b, l)
	if err != nil {
		return nil, err
	}
	l.base = len(s.blocks)
	l.initial, err = s.Checkpoint()
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (l *sluiceLoad) split(b *rooms.Bundle) error {
	i := slices.Index(b.RoomFiles, "sluice.scene")
	if i < 0 {
		return fmt.Errorf("level missing sluice.scene")
	}
	l.data = b.Scenes[i+1]
	l.guid = b.SceneIDs[i+1]
	b.SceneIDs = slices.Delete(b.SceneIDs, i+1, i+2)
	b.Scenes = slices.Delete(b.Scenes, i+1, i+2)
	b.RoomFiles = slices.Delete(b.RoomFiles, i, i+1)
	return nil
}

// RoomRequest owns a read-only view of the embedded scene. A worker can
// prepare it without touching a live simulation, even during a rewind.
type RoomRequest struct {
	guid        uuid.UUID
	data        []byte
	epoch, tick uint64
}
type PreparedRoom struct {
	request RoomRequest
	blocks  []Block
}

func (s *Session) PendingRoom() (RoomRequest, bool) {
	l := s.sluice
	if l == nil || l.phase != loadWaiting {
		return RoomRequest{}, false
	}
	return RoomRequest{l.guid, l.data, s.w.Epoch(), l.requested}, true
}
func (r RoomRequest) Tick() uint64 { return r.tick }
func (r RoomRequest) Same(other RoomRequest) bool {
	return len(r.data) > 0 && len(other.data) > 0 && &r.data[0] == &other.data[0] && r.epoch == other.epoch && r.tick == other.tick
}
func (r RoomRequest) Prepare() (*PreparedRoom, error) {
	blocks, err := DecodeBlocks(&rooms.Bundle{SceneIDs: []uuid.UUID{r.guid}, Scenes: [][]byte{r.data}})
	if err != nil {
		return nil, fmt.Errorf("sluice.scene: %w", err)
	}
	if len(blocks) == 0 {
		return nil, fmt.Errorf("sluice.scene: no collision geometry")
	}
	return &PreparedRoom{r, blocks}, nil
}

// StageRoom transfers a worker result to the host. Only a recorded
// ActivateSluice command can make its colliders observable.
func (s *Session) StageRoom(room *PreparedRoom) error {
	req, ok := s.PendingRoom()
	if !ok || room == nil || !req.Same(room.request) {
		return fmt.Errorf("stale sluice.scene result")
	}
	for _, b := range room.blocks {
		if _, ok := s.objects().Lookup(b.ID); ok {
			return fmt.Errorf("sluice.scene: duplicate entity %s", b.ID)
		}
	}
	s.sluice.staged = room
	return nil
}
func (s *Session) LoadingIndicator() bool {
	l := s.sluice
	return l != nil && l.phase == loadWaiting && s.Tick()-l.requested >= 30
}
func (s *Session) RoomFailed() bool { return s.sluice != nil && s.sluice.phase == loadFailed }

func (s *Session) transition(f Frame) error {
	l := s.sluice
	if l != nil {
		switch f.Command {
		case ActivateSluice:
			if l.phase == loadWaiting && l.staged != nil && !s.paused {
				if err := s.installRoom(l.staged.blocks); err != nil {
					return err
				}
				l.staged = nil
				l.phase = loadActive
				return nil
			}
		case FailSluice:
			if l.phase == loadWaiting && !s.paused {
				l.phase = loadFailed
				l.staged = nil
				s.paused = true
				return nil
			}
		case RetrySluice:
			if l.phase == loadFailed {
				l.phase = loadWaiting
				l.requested = f.Tick
				s.paused = false
				return nil
			}
		case ResetLevel:
			if l.phase == loadFailed {
				gains := s.audio
				if err := s.Restore(l.initial); err != nil {
					return err
				}
				s.audio = gains
				return nil
			}
		case None:
			if l.phase == loadFailed {
				return nil
			}
		}
	}
	return fmt.Errorf("invalid room command %d at tick %d", f.Command, f.Tick)
}

func (s *Session) installRoom(blocks []Block) error {
	if err := s.installBodies(blocks); err != nil {
		return err
	}
	s.blocks = append(slices.Clip(s.blocks), blocks...)
	s.objects().Propagate()
	return nil
}

func (s *Session) installBodies(blocks []Block) (err error) {
	st := s.objects()
	var added []uuid.UUID
	defer func() {
		if err != nil {
			for _, id := range added {
				if e, ok := st.Lookup(id); ok {
					_ = st.Destroy(e)
				}
			}
		}
	}()
	for _, b := range blocks {
		e, err := s.spawn(b.ID, b.Center)
		if err != nil {
			return err
		}
		added = append(added, b.ID)
		tr := st.Get(e, world.TransformComponentID).(*world.Transform)
		tr.Rotation = b.Rotation
		moving := true
		switch {
		case b.IsDoor():
			tr.Position = s.DoorPosition()
		case b.IsMapGate():
			tr.Position = s.MapDoor()
		case b.IsNorthGate():
			tr.Position = s.NorthDoor()
		case b.IsGalleryGate():
			tr.Position = s.GalleryDoor()
		case b.Seal() >= 0:
			tr.Position = s.SealPosition(b.Seal())
		default:
			moving = false
		}
		raw, err := st.Add(e, physics.ColliderComponentID)
		if err != nil {
			return err
		}
		raw.(*physics.Collider).HalfExtents = b.Size.Mul(.5)
		if moving {
			raw.(*physics.Collider).Motion = physics.MotionKinematic
		}
	}
	return s.dormant.apply(st, blocks)
}

// SluiceActive also covers the preloaded scenario and editor sessions.
func (s *Session) SluiceActive() bool { return s.sluice == nil || s.sluice.phase == loadActive }

// The store has a single way back to the hub. Once the Keeper is past
// its inner leaf, the sluice is two doors away and completely occluded.
// Never unload on a request to open the door: the Keeper can turn back.
func (s *Session) updateSluice() error {
	l := s.sluice
	p := s.Position()
	switch l.phase {
	case loadCold:
		if !s.hall.Powered || (!s.hall.OnPlate && !s.occupied) {
			return nil
		}
	case loadAway:
		if p[0] >= 17.65 || absZ(p[2]+27.1) >= 1.25 {
			return nil
		}
	case loadActive:
		if !s.hall.Pumps || p[0] < 17.65 || s.hall.Store.Doors[0] != 0 {
			return nil
		}
		return s.unloadSluice()
	default:
		return nil
	}
	l.phase = loadWaiting
	l.requested = s.Tick()
	return nil
}

func (s *Session) unloadSluice() error {
	l := s.sluice
	if err := s.releaseBodies(s.blocks[l.base:]); err != nil {
		return err
	}
	s.blocks = l.initial.blocks
	l.phase = loadAway
	l.requested = 0
	return nil
}

func (s *Session) StreamsSluice() bool { return s.sluice != nil }

// ResidentBlocks excludes the additive tail even when a preview route
// has already activated it before the window is initialized.
func (s *Session) ResidentBlocks() []Block {
	if l := s.sluice; l != nil {
		return l.initial.blocks
	}
	return s.blocks
}
