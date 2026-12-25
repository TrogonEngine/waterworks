package roomview

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/mapart"
)

func TestMapArchive(t *testing.T) {
	z, err := zip.NewReader(bytes.NewReader(mapArchive), int64(len(mapArchive)))
	if err != nil {
		t.Fatal(err)
	}
	var sum uint64
	var count int
	for _, l := range mapart.Layers() {
		for level := range gfx.MipCount(l.Width, l.Height) {
			f, err := z.Open(l.Path(level))
			if err != nil {
				t.Fatal(err)
			}
			stat, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			n := gfx.LevelBytes(l.Format, l.Width, l.Height, level)
			if stat.Size() != int64(n) {
				t.Fatal(l.Name, level, stat.Size(), n)
			}
			sum += n
			count++
		}
	}
	if count != len(z.File) || sum != 153791408 || len(mapArchive) > 160<<20 {
		t.Fatal(count, sum, len(mapArchive))
	}
	t.Logf("%d levels, %d BC bytes, %d packed bytes", count, sum, len(mapArchive))
}

func TestMapPreflight(t *testing.T) {
	for _, c := range []struct {
		budget, used uint64
		bc           bool
	}{{1024, 68, true}, {256, 68, true}, {256, 220, true}, {384, 65, false}, {1024, 128, false}} {
		budget, used := c.budget<<20, c.used<<20
		levels, err := mapLevels(gfx.MemoryStats{Budget: budget, Total: used}, 0, 0, c.bc)
		if err != nil {
			t.Fatal(err)
		}
		var sum uint64
		for i, l := range mapart.Layers() {
			f := l.Format
			if !c.bc {
				f = gfx.FormatRGBA8Unorm
			}
			for j := levels[i]; j < gfx.MipCount(l.Width, l.Height); j++ {
				sum += gfx.LevelBytes(f, l.Width, l.Height, j)
			}
		}
		if sum > 400<<20 || sum > budget/2 || sum+used > budget {
			t.Fatal(c, sum)
		}
	}
	// Another process holds most of a shared memory: the maps take less, and
	// leave a sixteenth of the budget to buffers that grow later.
	levels, err := mapLevels(gfx.MemoryStats{Budget: 384 << 20, Total: 70 << 20}, 384<<20, 310<<20, true)
	if err != nil {
		t.Fatal(err)
	}
	var sum uint64
	for i, l := range mapart.Layers() {
		for j := levels[i]; j < gfx.MipCount(l.Width, l.Height); j++ {
			sum += gfx.LevelBytes(l.Format, l.Width, l.Height, j)
		}
	}
	if sum > (384-310-24)<<20 {
		t.Fatal("maps take", sum)
	}
	// A large card where other programs use more than the game's own budget
	// has room all the same.
	alone, err := mapLevels(gfx.MemoryStats{Budget: 1 << 30, Total: 70 << 20}, 0, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, budget := range []uint64{0, 1 << 30} {
		if shared, err := mapLevels(gfx.MemoryStats{Budget: budget, Total: 70 << 20}, 32<<30, 8<<30, true); err != nil || shared != alone {
			t.Fatal(shared, alone, err)
		}
	}
	if _, err := mapLevels(gfx.MemoryStats{Budget: 256 << 20, Total: 256 << 20}, 0, 0, true); err == nil {
		t.Fatal("accepted a full heap")
	}
	if _, err := mapLevels(gfx.MemoryStats{}, 1<<30, ^uint64(0), true); err == nil {
		t.Fatal("usage plus reserve wrapped and made a full heap appear empty")
	}
}
