package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Replacing a reference image is a reviewed change. reviews.json beside the
// images holds the approved hash of each one and, for every replacement,
// both hashes, the reason and the person who looked at the two images.
//
//	go test ./cmd/headless -run Golden -update -reason "..." -reviewer "..."
var (
	updateReason   = flag.String("reason", "", "with -update: why the golden image changes")
	updateReviewer = flag.String("reviewer", "", "with -update: the person who compared the old and new image")
)

const reviewFile = "reviews.json"

type goldenChange struct {
	Image    string `json:"image"`
	Before   string `json:"before,omitempty"` // empty for a new image
	After    string `json:"after"`
	Reason   string `json:"reason"`
	Reviewer string `json:"reviewer"`
}

type goldenReviews struct {
	Images  map[string]string `json:"images"` // file name to SHA-256
	Changes []goldenChange    `json:"changes"`
}

var reviewMu sync.Mutex

func readReviews(dir string) (goldenReviews, error) {
	r := goldenReviews{Images: map[string]string{}}
	data, err := os.ReadFile(filepath.Join(dir, reviewFile))
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, fmt.Errorf("%s: %w", reviewFile, err)
	}
	if r.Images == nil {
		r.Images = map[string]string{}
	}
	return r, nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// replaceGolden writes img as the reference file in dir and records the
// change. The same bytes are not a change. A change without a reason and a
// reviewer is refused and leaves the reference as it was.
func replaceGolden(dir, file string, img *image.NRGBA, reason, reviewer string) (changed bool, err error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return false, err
	}
	reviewMu.Lock()
	defer reviewMu.Unlock()

	path := filepath.Join(dir, file)
	before := ""
	if old, err := os.ReadFile(path); err == nil {
		before = digest(old)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	after := digest(buf.Bytes())
	if before == after {
		return false, nil
	}
	reason, reviewer = strings.TrimSpace(reason), strings.TrimSpace(reviewer)
	if reason == "" || reviewer == "" {
		return false, fmt.Errorf("%s changes (%.12s to %.12s): -update needs -reason and -reviewer", file, before, after)
	}
	r, err := readReviews(dir)
	if err != nil {
		return false, err
	}
	r.Images[file] = after
	r.Changes = append(r.Changes, goldenChange{Image: file, Before: before, After: after, Reason: reason, Reviewer: reviewer})
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return false, err
	}
	return true, os.WriteFile(filepath.Join(dir, reviewFile), append(data, '\n'), 0o644)
}

// checkReviews reports every reference image in dir whose bytes are not the
// approved ones, and every incomplete or stale change record.
func checkReviews(dir string) []string {
	r, err := readReviews(dir)
	if err != nil {
		return []string{err.Error()}
	}
	var bad []string
	files, err := filepath.Glob(filepath.Join(dir, "*.png"))
	if err != nil {
		return []string{err.Error()}
	}
	seen := map[string]bool{}
	for _, path := range files {
		file := filepath.Base(path)
		seen[file] = true
		data, err := os.ReadFile(path)
		if err != nil {
			bad = append(bad, err.Error())
			continue
		}
		switch want, ok := r.Images[file]; {
		case !ok:
			bad = append(bad, file+" has no approved hash")
		case want != digest(data):
			bad = append(bad, fmt.Sprintf("%s is %.12s, approved is %.12s", file, digest(data), want))
		}
	}
	for file := range r.Images {
		if !seen[file] {
			bad = append(bad, file+" is approved but missing")
		}
	}
	last := map[string]string{}
	for i, c := range r.Changes {
		if c.Image == "" || c.After == "" || strings.TrimSpace(c.Reason) == "" || strings.TrimSpace(c.Reviewer) == "" {
			bad = append(bad, fmt.Sprintf("change %d is incomplete", i))
		}
		if prev, ok := last[c.Image]; ok && prev != c.Before {
			bad = append(bad, fmt.Sprintf("change %d of %s does not start from the previous one", i, c.Image))
		}
		last[c.Image] = c.After
	}
	for file, after := range last {
		if r.Images[file] != after {
			bad = append(bad, file+": the approved hash is not its last recorded change")
		}
	}
	return bad
}

// TestGoldenReviews fails when a reference image was replaced without a
// record. It reads no pixels, so it also runs on the null backend.
func TestGoldenReviews(t *testing.T) {
	for _, msg := range checkReviews(goldenDir) {
		t.Error(msg)
	}
}

func TestReplaceGolden(t *testing.T) {
	dir := t.TempDir()
	first := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	second := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	second.Pix[0] = 255

	if _, err := replaceGolden(dir, "a.png", first, "", "Ana"); err == nil {
		t.Fatal("a new image was written without a reason")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.png")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the refused image was written")
	}
	if changed, err := replaceGolden(dir, "a.png", first, "first render", "Ana"); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if changed, err := replaceGolden(dir, "a.png", first, "", ""); err != nil || changed {
		t.Fatal("the same bytes must pass without a record:", changed, err)
	}
	if _, err := replaceGolden(dir, "a.png", second, "brighter corner", " "); err == nil {
		t.Fatal("a replacement was written without a reviewer")
	}
	if changed, err := replaceGolden(dir, "a.png", second, "brighter corner", "Ana"); err != nil || !changed {
		t.Fatal(changed, err)
	}
	r, err := readReviews(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Changes) != 2 || r.Changes[0].Before != "" || r.Changes[1].Before != r.Changes[0].After ||
		r.Changes[1].Reason != "brighter corner" || r.Changes[1].Reviewer != "Ana" || r.Images["a.png"] != r.Changes[1].After {
		t.Fatalf("%+v", r)
	}
	if bad := checkReviews(dir); len(bad) != 0 {
		t.Fatal(bad)
	}

	// A reference replaced by hand, and one never approved, are both caught.
	if err := os.WriteFile(filepath.Join(dir, "a.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.png"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if bad := checkReviews(dir); len(bad) != 2 {
		t.Fatal(bad)
	}
}
