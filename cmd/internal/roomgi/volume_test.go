package roomgi

import (
	"math"
	"testing"
)

func TestVolumes(t *testing.T) {
	for _, room := range []int{-1, 0, 4, 5, 6} {
		if Volume(room) != nil {
			t.Fatalf("unexpected bake for room %d", room)
		}
	}
	for room := 1; room <= 3; room++ {
		v := Volume(room)
		if v == nil || v != Volume(room) || v.Version == 0 || len(v.SH) != v.Res[0]*v.Res[1]*v.Res[2] {
			t.Fatalf("room %d: missing or unstable volume", room)
		}
		if allocs := testing.AllocsPerRun(100, func() {
			if v != Volume(room) {
				t.Fatal("replaced volume")
			}
		}); allocs != 0 {
			t.Fatalf("room %d: %v allocations per lookup", room, allocs)
		}
		var sum, directional float64
		for _, sh := range v.SH {
			for band, c := range sh {
				for _, f := range c {
					if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
						t.Fatalf("room %d: non-finite irradiance", room)
					}
					if band == 0 {
						if f < 0 {
							t.Fatal("negative mean radiance")
						}
						sum += float64(f)
					} else {
						directional += math.Abs(float64(f))
					}
				}
			}
		}
		mean := .282095 * sum / (3 * float64(len(v.SH)))
		if mean < .001 || directional < .01*sum {
			t.Fatalf("room %d: no directional light", room)
		}
		t.Logf("room %d: %v, mean diffuse %.6f", room, v.Res, mean)
	}
}
