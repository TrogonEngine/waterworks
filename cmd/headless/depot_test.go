package main

import (
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// Room 7: with all sixty tenders awake in view, the skinned palettes stay
// within the 64 budget and the joint buffer never overflows.
func TestGoldenDepotSkinned(t *testing.T) {
	for _, backend := range goldenBackends(t) {
		if backend != gfx.BackendVulkan {
			continue
		}
		r := renderGolden(t, backend, goldenCase{route: "../../testdata/captures/depot.json", width: 320, height: 180, frames: 1})
		if r == nil {
			return
		}
		s := r.Stats
		t.Logf("depot: %d skinned palettes, %d joint overflows, %.0f draws, %.0f instances", s.PoseSamples, s.JointOverflows, r.MeanDraws, r.MeanInstances)
		if s.PoseSamples < 40 || s.PoseSamples > 64 || s.JointOverflows != 0 {
			t.Fatalf("skinned palettes %d, overflows %d", s.PoseSamples, s.JointOverflows)
		}
		return
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for the room capture")
}
