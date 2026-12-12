package roomview

import (
	"testing"

	"github.com/trogonengine/waterworks/game/session"
)

// The store mixes three shapes and six glass colours. The sample's five
// decoys copy its look, so the code's address is the only way to find it.
func TestBottleLooks(t *testing.T) {
	var shapes [3]int
	var colours [6]int
	same := 0
	for i := range 12 {
		for j := range 10 {
			for k := range 75 {
				s, c := bottleLook([3]int{i, j, k})
				shapes[s]++
				colours[c]++
				if k > 0 {
					if ps, pc := bottleLook([3]int{i, j, k - 1}); ps == s && pc == c {
						same++
					}
				}
			}
		}
	}
	for s, n := range shapes {
		if n < 2700 || n > 3300 {
			t.Errorf("shape %d on %d of 9,000 bottles", s, n)
		}
	}
	for c, n := range colours {
		if n < 1200 || n > 1800 {
			t.Errorf("colour %d on %d of 9,000 bottles", c, n)
		}
	}
	// Chance alone gives about 1 in 18 neighbours the same look.
	if same > 9000/12 {
		t.Errorf("%d neighbours share shape and colour", same)
	}
	all := session.Carriable()
	s0, c0 := bottleLook(all[0])
	for _, a := range all[1:] {
		if s, c := bottleLook(a); s != s0 || c != c0 {
			t.Errorf("decoy %v looks like (%d, %d), the sample (%d, %d)", a, s, c, s0, c0)
		}
	}
	t.Logf("shapes %v, colours %v, %d matching neighbours; sample shape %d colour %d", shapes, colours, same, s0, c0)
}
