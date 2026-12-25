//go:build linux && dev

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/text/shape"
)

// TestBookLavapipe runs the real game on a disposable 1280x720 X server.
// Requires xvfb-run, xauth, ImageMagick import and the Mesa lavapipe ICD.
// GOD3_BOOK_REFERENCE optionally points at an earlier capture directory.
// Compare only the opaque panel, excluding the changing 3D background.
// The ar and he runs load test-only catalogues (testdata/loc) and check
// that the shaped right-to-left lines end at the right of the text area.
//
//	GOD3_TEST_BOOK_CAPTURE=1 VK_DRIVER_FILES=/usr/share/vulkan/icd.d/lvp_icd.x86_64.json \
//	  GOD3_GOLDEN_OUT=/tmp/reader go test -count=1 -tags dev ./cmd/game -run '^TestBookLavapipe$'
func TestBookLavapipe(t *testing.T) {
	if os.Getenv("GOD3_TEST_BOOK_CAPTURE") != "1" {
		t.Skip("requires isolated Xvfb and lavapipe")
	}
	const child = "GOD3_BOOK_CAPTURE_CHILD"
	if name := os.Getenv(child); name != "" {
		bookCaptures(t, name)
		return
	}
	for _, locale := range []string{"en", "pt-BR"} {
		for _, suffix := range []string{"", "-pseudo"} {
			t.Run(locale+suffix, func(t *testing.T) {
				runInXvfb(t, child, locale+suffix, locale, "TestBookLavapipe")
			})
		}
	}
	// Test-only right-to-left catalogues for the book (testdata/loc).
	for _, locale := range []string{"ar", "he"} {
		t.Run(locale, func(t *testing.T) {
			runInXvfb(t, child, locale, "en", "TestBookLavapipe")
		})
	}
}

func bookCaptures(t *testing.T, name string) {
	flags := []string{"-preset=Low"}
	if strings.HasSuffix(name, "-pseudo") {
		flags = append(flags, "-pseudo")
	}
	rtl := name == "ar" || name == "he"
	if rtl {
		flags = append(flags, "-test-locale="+name)
	}
	dir := os.Getenv("GOD3_GOLDEN_OUT")
	if dir == "" {
		dir = t.TempDir()
	}
	dir, err := filepath.Abs(filepath.Join(dir, "book-"+name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ref := os.Getenv("GOD3_BOOK_REFERENCE")
	if ref != "" {
		ref, err = filepath.Abs(filepath.Join(ref, "book-"+name))
		if err != nil {
			t.Fatal(err)
		}
		if dir == ref {
			t.Fatal("use separate output and reference directories")
		}
	}
	seen := make(map[[32]byte]string)
	var openPanel *image.RGBA
	runBookWindow(t, "x11", flags, func(c *client, stage int, line string) error {
		if stage == 1 {
			caps := c.app.MustResource[gfx.Renderer]().Caps()
			t.Log(caps.String())
			if caps.Backend != gfx.BackendVulkan || !strings.Contains(caps.Adapter, "llvmpipe") {
				return fmt.Errorf("expected lavapipe, got %v", caps)
			}
			want := strings.TrimSuffix(name, "-pseudo")
			if rtl {
				want = "en" // the saved preference; the catalogue overrides it
				if title := c.locale.Format("book.title", 0, nil); !shape.BaseRTL(title) {
					return fmt.Errorf("catalogue title %q is not right to left", title)
				}
			}
			if c.prefs.Language != want {
				return fmt.Errorf("wrong language %q", c.prefs.Language)
			}
		}
		data, err := captureX11(t.Context())
		if err != nil {
			return err
		}
		panel, err := bookPanelPixels(data)
		if err != nil {
			return err
		}
		if line == "" {
			line = "closed"
		}
		path := filepath.Join(dir, fmt.Sprintf("%02d-%s.png", stage, line))
		if err := os.WriteFile(path, data, 0600); err != nil {
			return err
		}
		t.Logf("%s panel sha256 %x", path, sha256.Sum256(panel.Pix))
		if stage == 8 {
			// The last visible page must give way to the 3D view on resume.
			changed := 0
			for i := 0; i < len(panel.Pix); i += 4 {
				if panel.Pix[i] != openPanel.Pix[i] {
					changed++
				}
			}
			if changed < panel.Bounds().Dx()*panel.Bounds().Dy()/2 {
				return fmt.Errorf("only %d pixels changed after closing the book", changed)
			}
			return nil
		}
		openPanel = panel
		src := c.panel.Image()
		if src != nil && src.Bounds() != panel.Bounds() {
			// A screen file draws the book in the middle of its canvas.
			at := src.Bounds().Size().Sub(panel.Bounds().Size()).Div(2)
			book := image.NewRGBA(panel.Bounds())
			draw.Draw(book, book.Rect, src, at, draw.Src)
			src = book
		}
		if src == nil || src.Bounds() != panel.Bounds() || !bytes.Equal(src.Pix, panel.Pix) {
			return fmt.Errorf("%s does not match the presented UI", line)
		}
		// Check text independently of the compositing comparison. A missing
		// glyph run or a stale page can also be wrong in the source panel.
		body := panel.Pix[120*panel.Stride : 240*panel.Stride]
		hash := sha256.Sum256(body)
		if stage == 7 {
			if seen[hash] != line {
				return fmt.Errorf("page up did not restore %s", line)
			}
		} else if prior, ok := seen[hash]; ok {
			return fmt.Errorf("stale body %s -> %s", prior, line)
		}
		seen[hash] = line
		for row := range 3 {
			ink := 0
			for y := 120 + 40*row; y < 160+40*row; y++ {
				for x := 28; x < 710; x++ {
					if panel.RGBAAt(x, y).R < 128 {
						ink++
					}
				}
			}
			if ink < 100 {
				return fmt.Errorf("%s row %d has only %d ink pixels", line, row, ink)
			}
			if rtl {
				// Shaped right-to-left lines end at the right of the text area.
				right := 0
				for y := 120 + 40*row; y < 160+40*row; y++ {
					for x := 28; x < 710; x++ {
						if panel.RGBAAt(x, y).R < 128 {
							right = max(right, x)
						}
					}
				}
				if right < 686 || right > 694 {
					return fmt.Errorf("%s row %d ends at x %d, not right aligned", line, row, right)
				}
			}
		}
		top, bottom := panel.RGBAAt(713, 130), panel.RGBAAt(713, 230)
		if top == bottom || (top.R > bottom.R) != strings.HasSuffix(line, ".1") {
			return fmt.Errorf("%s has incorrect scroll thumb", line)
		}
		if ref != "" {
			reference, err := os.ReadFile(filepath.Join(ref, filepath.Base(path)))
			if err != nil {
				return err
			}
			want, err := bookPanelPixels(reference)
			if err != nil {
				return err
			}
			if !bytes.Equal(want.Pix, panel.Pix) {
				return fmt.Errorf("panel differs from reference %s", path)
			}
		}
		return nil
	})
}

func bookPanelPixels(data []byte) (*image.RGBA, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if img.Bounds() != image.Rect(0, 0, 1280, 720) {
		return nil, fmt.Errorf("unexpected capture bounds %v", img.Bounds())
	}
	panel := image.NewRGBA(image.Rect(0, 0, 744, 338))
	draw.Draw(panel, panel.Bounds(), img, image.Pt(268, 191), draw.Src)
	return panel, nil
}
