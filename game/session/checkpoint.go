//god3:sim

package session

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/core"
)

// Checkpoint captures a session at a completed input tick. Input ticks
// include menu commands while simulation ticks stop during a pause.
type Checkpoint struct {
	load       roomState
	blocks     []Block
	galleryOff bool
	resources  *core.ResourceCheckpoint
	tick       uint64
	keeper     uuid.UUID
	frame      Frame
	yaw, pitch float32
	paused     bool
	audio      [5]float32
}

func (s *Session) Checkpoint() (Checkpoint, error) {
	r, err := s.w.CheckpointResources()
	if err != nil {
		return Checkpoint{}, err
	}
	var load roomState
	if s.sluice != nil {
		load = s.sluice.roomState
	}
	return Checkpoint{load: load, blocks: s.blocks, galleryOff: s.gallery != nil && s.gallery.away, resources: r, tick: s.app.Clock().Tick(), keeper: s.objects().ID(s.keeper), frame: s.frame, yaw: s.yaw, pitch: s.pitch, paused: s.paused, audio: s.audio}, nil
}

// Restore rewinds this session. Rebind entity handles by stable identity
// because the store may reuse the same index with a new generation.
func (s *Session) Restore(c Checkpoint) error {
	if err := s.w.RestoreResources(c.resources); err != nil {
		return err
	}
	keeper, ok := s.objects().Lookup(c.keeper)
	if !ok {
		return fmt.Errorf("keeper %s missing from checkpoint", c.keeper)
	}
	s.keeper = keeper
	if l := s.sluice; l != nil {
		l.roomState = c.load
		l.staged = nil
		s.blocks = c.blocks
	}
	if g := s.gallery; g != nil {
		g.away = c.galleryOff
	}
	s.app.Clock().Restore(c.tick)
	s.frame, s.yaw, s.pitch, s.paused, s.audio = c.frame, c.yaw, c.pitch, c.paused, c.audio
	return nil
}
