package main

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	contract "github.com/trogonengine/trogon/core/contracts/ui"
)

// TestDocumentRTL lays out a book page in Arabic and Hebrew through the
// shaper this binary installs. Each line starts at the right edge of the
// page and is as wide as the shaped run, not gogpu/ui's per-rune sum.
// GOD3_GOLDEN_OUT, when set, receives the pages as PNG for review.
func TestDocumentRTL(t *testing.T) {
	// plugins/ui document geometry: margin 28, page 688 wide with a 6 px
	// track, line rows 40 px under a 92 px header, labels padded 18 px.
	const margin, header, row, pad, page = 28, 92, 40, 18, 688
	const right = margin + page - 6 - pad
	for _, tc := range []struct {
		name  string
		lines []string
	}{
		{"ar", []string{"ابدأ عند المضخة C.", "ابحث عن المعيّن الذهبي", "عند المضخة ١٢ شرقًا."}},
		{"he", []string{"התחל במשאבה C.", "חפש את המעוין הזהוב", "בַּמַּשְׁאֵבָה 12 מִזְרָחָה."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := contract.Panel{Title: tc.lines[0], Subtitle: "1 / 3", Focus: -1, Document: contract.Document{Total: 3, Visible: 3}}
			for _, s := range tc.lines {
				p.Add(contract.Item{Text: s, Disabled: true})
			}
			for _, s := range []string{"<", ">", "x"} {
				p.Add(contract.Item{Kind: contract.Button, Text: s})
			}
			host := newPanelHost()
			host.Show(p)
			img := host.Image()
			if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
				writePNG(t, filepath.Join(dir, "document-"+tc.name+".png"), img)
			}
			for i, s := range tc.lines {
				top := margin + header + row*i
				lo, hi := inkSpan(img, margin, margin+page-6, top, top+row)
				want := host.Shaper.Layout(s, 21, i == 0).Width()
				if math.Abs(float64(hi+1-right)) > 4 {
					t.Errorf("line %d ends at x %d, want the right edge %d", i, hi+1, right)
				}
				if got := float64(hi + 1 - lo); math.Abs(got-want) > 4 {
					t.Errorf("line %d is %.0f px wide, shaped width %.1f", i, got, want)
				}
			}
		})
	}
}

// inkSpan returns the first and last columns in the rectangle with dark ink
// on the paper.
func inkSpan(img *image.RGBA, x0, x1, y0, y1 int) (lo, hi int) {
	lo, hi = x1, x0-1
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if img.RGBAAt(x, y).R < 128 {
				lo, hi = min(lo, x), max(hi, x)
			}
		}
	}
	return lo, hi
}

func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
