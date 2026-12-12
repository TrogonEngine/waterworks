//god3:sim

package session

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/script"
)

const galleryGate = "e09abc96-e374-5fba-bb84-cf113c709a6e"

type Gallery struct {
	Gate                int
	Dial, Columns, Wait [4]int
}

func (g Gallery) Solved() bool {
	for i, n := range g.Dial {
		if n != Pattern(i) {
			return false
		}
	}
	return true
}
func Pattern(i int) int             { return [4]int{1, 3, 2, 1}[i] }
func (b Block) IsGalleryGate() bool { return b.ID == uuid.MustParse(galleryGate) }
func (b Block) BoardIndex() int {
	for i, id := range [...]string{"9a8250d7-028c-5344-a4ee-be1ceaf8947f", "e20755cd-bf47-5f51-a9e4-a11d4f9a39e5", "da69b900-1e5c-59c7-9717-7aea92d51a38", "60800f31-c53a-5253-a941-2d6980fa3aa0"} {
		if b.ID == uuid.MustParse(id) {
			return i
		}
	}
	return -1
}
func (s *Session) GalleryDoor() mgl32.Vec3 {
	p := s.gate.Center
	p[2] -= float32(float32(s.hall.Gallery.Gate) * .035)
	return p
}
func (s *Session) Board() int { return s.boardAt(s.Position()) }
func (s *Session) boardAt(feet mgl32.Vec3) int {
	if !s.hall.Pumps {
		return -1
	}
	feet[1] += 1.5
	for i, b := range s.boards {
		if b.ID != (uuid.UUID{}) && b.Center.Sub(feet).Len() <= 1.85 {
			return i
		}
	}
	return -1
}
func (s *Session) startBoards() {
	for i, b := range s.boards {
		if b.ID == (uuid.UUID{}) {
			continue
		}
		s.scripts.Start(b.ID, "gallery.chase", func(c *script.Ctx) {
			g := &s.hall.Gallery
			for {
				if g.Wait[i] > 0 {
					g.Wait[i]--
				}
				if g.Wait[i] == 0 {
					goal := 0
					if g.Dial[i] == Pattern(i) {
						goal = 8
					}
					if g.Columns[i] != goal {
						if goal == 8 {
							g.Columns[i]++
						} else {
							g.Columns[i]--
						}
						g.Wait[i] = 20
					}
				}
				c.WaitTicks(1)
			}
		})
	}
}
