//god3:sim

// Package objective resolves one actor's interactions in fixed steps.
// The caller owns the map, hit testing, input and consequences for the scene.
package objective

// Mask assigns one bit per item or mechanism. Item and mechanism IDs
// occupy separate sets. Keep assignments stable across checkpoints.
type Mask uint64

// State is a value suitable for copying into a simulation checkpoint.
// Zero starts the first stage with no inventory or active mechanisms.
type State struct {
	Stage               uint16
	Held, Spent, Active Mask
}

// A Rule requires its From stage, all Required switches and possession
// of every item it consumes. Take acquires unique items. Activate latches
// switches once. Set From and To equal for an optional interaction.
type Rule struct {
	From, To                          uint16
	Required, Take, Consume, Activate Mask
}

func (s State) Allows(r Rule) bool {
	return s.Stage == r.From && s.Active&r.Required == r.Required &&
		s.Held&r.Consume == r.Consume && (s.Held|s.Spent)&r.Take == 0 &&
		s.Active&r.Activate == 0 && (r.From != r.To || r.Take|r.Consume|r.Activate != 0)
}

// Resolve the complete input batch for a tick in caller priority order.
// Only the first eligible rule commits. Even if it unlocks a second rule,
// the actor needs another tick to use it. A negative index means no change.
func (s State) Resolve(candidates ...Rule) (State, int) {
	for i, r := range candidates {
		if !s.Allows(r) {
			continue
		}
		s.Held = s.Held&^r.Consume | r.Take
		s.Spent |= r.Consume
		s.Active |= r.Activate
		s.Stage = r.To
		return s, i
	}
	return s, -1
}

// Hold counts consecutive eligible ticks on one target. Keep a counter
// per target and call once per tick, including while out of range. The
// completion edge fires only once until the player leaves or releases.
func Hold(elapsed, required int, inRange, pressed bool) (int, bool) {
	if !inRange || !pressed || required <= 0 {
		return 0, false
	}
	if elapsed >= required {
		return required, false
	}
	elapsed++
	return elapsed, elapsed == required
}
