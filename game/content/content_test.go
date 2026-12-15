//go:build !js

package content

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/waterworks/game/internal/pakbake"
)

// TestPakStartupCheck: the embedded pak passes the startup check (header,
// index, footer, 64-byte entry alignment, limits), every entry matches
// its checksum, and the pak is within the confirmed size (§14: 300 MiB).
func TestPakStartupCheck(t *testing.T) {
	p, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Verify(); err != nil {
		t.Fatal(err)
	}
	if n := p.Size(); n > MaxPakBytes || n != int64(Size()) {
		t.Fatalf("the pak is %d bytes, over %d", n, MaxPakBytes)
	}
	t.Logf("waterworks.pak: %d entries, %d bytes", p.Len(), p.Size())
}

// copyAssets copies the source asset tree to dst.
func copyAssets(t *testing.T, dst string) {
	t.Helper()
	src := filepath.Join("..", "..", "assets")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if d.Name() == ".engine" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestEmbeddedPakIsCurrent bakes assets/ twice, from two copies in
// unrelated directories with their own caches, and byte-compares both
// paks with each other and with the embedded one (§15.15: CI double-bakes
// and byte-compares; M6.11: two clean paths give one pak hash). If it
// fails after a source change, run go generate ./game/content.
func TestEmbeddedPakIsCurrent(t *testing.T) {
	var sums [2]string
	for i, root := range []string{filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "deeper", "b")} {
		copyAssets(t, root)
		var buf bytes.Buffer
		if err := pakbake.Write(t.Context(), root, &buf); err != nil {
			t.Fatal(err)
		}
		s := sha256.Sum256(buf.Bytes())
		sums[i] = hex.EncodeToString(s[:])
		if buf.String() != packed {
			t.Fatalf("bake %d differs from the embedded waterworks.pak: run go generate ./game/content", i)
		}
	}
	if sums[0] != sums[1] {
		t.Fatalf("two clean bakes: %s and %s", sums[0], sums[1])
	}
	t.Logf("waterworks.pak sha256 %s", sums[0])
}
