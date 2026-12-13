package session

import (
	"testing"
	"uuid"

	"github.com/trogonengine/waterworks/game/settings"
)

// A fault whose target blocks are missing or unknown to the store is
// refused and leaves the blocks as they were.
func TestApplyFaultMissingTargets(t *testing.T) {
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	all := s.blocks
	for _, hook := range []string{"risers-40", "bay-in-aisle"} {
		s.blocks = nil
		if err := s.ApplyFault(hook); err == nil {
			t.Errorf("%s applied without its blocks", hook)
		}
		s.blocks = append([]Block(nil), all...)
		for i := range s.blocks {
			s.blocks[i].ID = uuid.UUID{0xff, byte(i), byte(i >> 8)}
		}
		before := append([]Block(nil), s.blocks...)
		if err := s.ApplyFault(hook); err == nil {
			t.Errorf("%s applied to blocks the store does not hold", hook)
		}
		for i := range before {
			if s.blocks[i] != before[i] {
				t.Fatalf("%s changed %s", hook, before[i].Name)
			}
		}
	}
	s.blocks = all
}
