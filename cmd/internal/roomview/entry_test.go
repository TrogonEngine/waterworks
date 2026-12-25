package roomview

import (
	"errors"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi"
)

type entryRenderer struct {
	gfx.Renderer
	live                        gfx.ProbeID
	created, updated, destroyed int
	fail                        error
}

func (r *entryRenderer) CreateProbe(string) (gfx.ProbeID, error) {
	if r.fail != nil {
		return 0, r.fail
	}
	if r.live != 0 {
		return 0, errors.New("entry probe already allocated")
	}
	r.created++
	r.live = gfx.ProbeID(r.created)
	return r.live, nil
}
func (r *entryRenderer) CaptureProbe(id gfx.ProbeID) error {
	if id == 0 || id != r.live {
		return gfx.ErrInvalidHandle
	}
	if r.fail != nil {
		return r.fail
	}
	r.updated++
	return nil
}
func (r *entryRenderer) DestroyProbe(id gfx.ProbeID) error {
	if id == 0 || id != r.live {
		return gfx.ErrInvalidHandle
	}
	r.destroyed++
	r.live = 0
	return nil
}

func TestEntryProbeLifetime(t *testing.T) {
	var v View
	door := uuid.MustParse("337e0d4d-3389-4349-8933-b29e693fc202")
	if err := v.entry.build(door); err != nil {
		t.Fatal(err)
	}
	var p gfx.FramePacket
	r := &entryRenderer{}
	draw := func(z float32, powered, placed bool) {
		t.Helper()
		p.Probes = p.Probes[:0]
		err := v.entry.draw(&p, r, point{0, 0, z}, powered)
		if err != r.fail {
			t.Fatalf("draw error %v, want %v", err, r.fail)
		}
		if placed {
			if len(p.Probes) != 1 || p.Probes[0].Probe != r.live || r.live == 0 || p.Probes[0].BoxMin != (point{-4, 0, -4}) || p.Probes[0].BoxMax != (point{4, 3, 4}) {
				t.Fatal("bad probe", p.Probes)
			}
		} else if len(p.Probes) != 0 || r.live != 0 {
			t.Fatal("leaked probe", p.Probes, r.live)
		}
	}
	draw(0, false, false)
	p.Instances = []gfx.Instance{{Entity: door}}
	r.fail = errors.New("no slots")
	draw(0, false, false)
	r.fail = nil
	draw(0, false, true)
	draw(0, true, true)
	draw(0, true, true)
	draw(-7.5, true, true)
	draw(-7, true, true)
	if r.created != 1 || r.updated != 1 {
		t.Fatal("repeated capture", r)
	}
	r.fail = errors.New("capture failed")
	draw(0, false, false)
	r.fail = nil
	draw(0, false, true)
	previous := r
	r = &entryRenderer{}
	draw(0, false, true)
	if previous.live != 0 || previous.created != previous.destroyed {
		t.Fatal("old renderer retained its probe")
	}
	for range 200 {
		draw(-48, true, false)
		draw(-7.5, true, false)
		draw(-6, true, true)
	}
	v.Close()
	v.Close()
	if r.live != 0 || r.created != 201 || r.destroyed != 201 {
		t.Fatal("probe lifetime", r)
	}
}

type skyRenderer struct {
	entryRenderer
	size uint32
}

func (r *skyRenderer) EnvironmentSize() uint32 { return r.size }

func TestEntrySkyLifetime(t *testing.T) {
	var v View
	door := uuid.MustParse("337e0d4d-3389-4349-8933-b29e693fc202")
	if err := v.entry.build(door); err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	var p gfx.FramePacket
	p.Instances = []gfx.Instance{{Entity: door}}
	// Reuse one packet across renderer changes. Exercise both directions
	// of the one-metre dead band with and without a matching bake.
	for _, size := range []uint32{64, 32, 16} {
		r := &skyRenderer{size: size}
		day := roomgi.Daylight(size)
		if (size == 32) != (day == nil) {
			t.Fatal("wrong sky for probe resolution", size)
		}
		for _, step := range []struct {
			z      float32
			placed bool
		}{{0, true}, {-7.5, true}, {-8.3, false}, {-7.5, false}, {-7, true}} {
			p.Probes = p.Probes[:0]
			if err := v.entry.draw(&p, r, point{0, 0, step.z}, true); err != nil {
				t.Fatal(err)
			}
			want := day
			if !step.placed {
				want = nil
			}
			if p.Environment.IBL != want || (len(p.Probes) == 1) != step.placed {
				t.Fatalf("sky and probe out of sync at z %v with size %d", step.z, size)
			}
		}
	}
}
