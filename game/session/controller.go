package session

import (
	"fmt"

	"github.com/trogonengine/trogon/core/contracts/physics"
)

// SetStepHeight changes the player controller between ticks. The setting
// belongs to the current play session, not the level on disk. Like other
// simulation changes outside the input stream, this is intended for
// isolated runs. Session.Record does not record controller overrides.
func (s *Session) SetStepHeight(metres float32) error {
	if !(metres >= 0 && metres <= 1) {
		return fmt.Errorf("step height must be in 0..1 m")
	}
	body, ok := s.objects().Get(s.keeper, physics.CharacterBodyComponentID).(*physics.CharacterBody)
	if !ok || body == nil {
		return fmt.Errorf("player has no character body")
	}
	body.StepHeight = metres
	return nil
}
