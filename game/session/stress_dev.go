//go:build dev

package session

import (
	"encoding/binary"
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/core/script"
)

// GalleryStress tracks marker scripts in the same scheduler as the doors
// and switchboards. The fixture is only for independent benchmark sessions.
type GalleryStress struct {
	session *Session
	last    [5000]uint64
	lit     [5000]bool
}

func (s *Session) StartGalleryStress() (*GalleryStress, error) {
	if !s.Hall().Gallery.Solved() {
		return nil, fmt.Errorf("gallery circuit is not powered")
	}
	g := &GalleryStress{session: s}
	st := s.objects()
	for i := range g.last {
		id := uuid.MustParse("cfd44f32-9500-57ab-b336-4ef300000000")
		binary.BigEndian.PutUint32(id[12:], uint32(i+1))
		if _, err := st.Spawn(id); err != nil {
			return nil, err
		}
		s.scripts.Start(id, "gallery.flicker", func(c *script.Ctx) {
			for {
				g.lit[i] = !g.lit[i]
				g.last[i] = c.Tick()
				c.WaitTicks(20)
			}
		})
	}
	return g, nil
}

// Live counts only markers resumed within their most recent flicker period.
func (g *GalleryStress) Live() int {
	tick := g.session.Tick()
	n := 0
	for _, last := range g.last {
		if last > 0 && tick-last < 20 {
			n++
		}
	}
	return n
}
