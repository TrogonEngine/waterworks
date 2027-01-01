package main

import (
	"image"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

// refgame.r6.capture tests the symbols' colour order independently of
// exposure and backend rounding. Require a patch, not just one pixel.
func symbolsInOrder(img *image.NRGBA) bool {
	order, ok := readValveSymbols(img)
	return ok && order == [3]int{2, 0, 1}
}

// Decode the three patches independently from the combination checked
// by the simulation. Gold denotes the east valve, blue west, green centre.
func readValveSymbols(img *image.NRGBA) ([3]int, bool) {
	var order [3]int
	var seen [3]bool
	for i, x := range []int{117, 160, 202} {
		for y := 66; y <= 70; y++ {
			for dx := -2; dx <= 2; dx++ {
				c := img.NRGBAAt(x+dx, y)
				r, g, b := int(c.R), int(c.G), int(c.B)
				var valve int
				switch {
				case g < 120:
					return order, false
				case r > b+65 && g > b+60:
					valve = 2
				case b > g+8 && g > r+50:
					valve = 0
				case g > b+15 && b > r+25:
					valve = 1
				default:
					return order, false
				}
				if y == 66 && dx == -2 {
					if seen[valve] {
						return order, false
					}
					seen[valve], order[i] = true, valve
				} else if order[i] != valve {
					return order, false
				}
			}
		}
	}
	return order, true
}

func TestGoldenRouteLectern(t *testing.T) {
	for _, backend := range goldenBackends(t) {
		if backend != gfx.BackendVulkan {
			continue
		}
		img := renderGolden(t, backend, goldenCase{route: "../../testdata/captures/lectern.json", width: 320, height: 180}).Image
		if !symbolsInOrder(img) {
			t.Fatalf("expected gold, blue, green, got %v %v %v", img.NRGBAAt(117, 68), img.NRGBAAt(160, 68), img.NRGBAAt(202, 68))
		}
		for y := 60; y <= 76; y++ {
			for x := 109; x <= 125; x++ {
				a, b := img.NRGBAAt(x, y), img.NRGBAAt(x+85, y)
				img.SetNRGBA(x, y, b)
				img.SetNRGBA(x+85, y, a)
			}
		}
		if symbolsInOrder(img) {
			t.Fatal("accepted swapped symbols")
		}
		return
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for the room capture")
}

func TestGoldenStoreDrawBudget(t *testing.T) {
	for _, backend := range goldenBackends(t) {
		if backend != gfx.BackendVulkan {
			continue
		}
		for _, name := range []string{"aisle6", "vestibule"} {
			t.Run(name, func(t *testing.T) {
				r := renderGolden(t, backend, goldenCase{route: "../../testdata/captures/" + name + ".json", width: 320, height: 180, frames: 1})
				if r.MeanDraws > 300 || r.MeanInstances < 9000 {
					t.Fatalf("store: %.0f draws, %.0f instances across passes", r.MeanDraws, r.MeanInstances)
				}
			})
		}
		return
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for store captures")
}

// Steam scatters blue light over the tan ceiling above pump C. Compare
// two small patches on the same surface to tolerate driver rounding.
func TestGoldenPumpSteam(t *testing.T) {
	for _, backend := range goldenBackends(t) {
		if backend != gfx.BackendVulkan {
			continue
		}
		img := renderGolden(t, backend, goldenCase{route: "../../testdata/captures/steam.json", width: 320, height: 180}).Image
		checkSteam(t, img)
		return
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for the room capture")
}

func checkSteam(t *testing.T, img *image.NRGBA) {
	t.Helper()
	for y := 14; y < 24; y++ {
		for x := 179; x < 183; x++ {
			plume, ceiling := img.NRGBAAt(x, y), img.NRGBAAt(x-22, y)
			if int(plume.B) < int(ceiling.B)+20 || int(plume.R) < int(ceiling.R)+5 {
				t.Fatalf("missing plume at %d,%d, steam %v ceiling %v", x, y, plume, ceiling)
			}
		}
	}
}

func waterworksPlugins(o headless.Options) ([]core.Plugin, error) {
	o.WorldAssets = testscene.WaterworksAssets()
	return headless.WorldPlugins(o)
}
