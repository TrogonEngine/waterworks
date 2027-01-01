//god3:sim

package session

import (
	"math"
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

// The gallery is a sub-scene of its own in a streaming session: once the
// Keeper is well away and nothing in it is moving, its bodies and board
// scripts are released, and they come back as the Keeper returns. Its
// counters stay in Hall, so the chase resumes where it stopped; only
// runtime fields of its bodies wait in the dormant rooms.
const (
	galleryGUID   = "ada0b846-5872-5326-b3d8-3e7e1dd9b966"
	galleryReload = 6  // m from the gallery's floor plan: load
	galleryLeave  = 10 // m: unload, once at rest
)

type galleryLoad struct {
	blocks []Block
	lo, hi mgl32.Vec2 // floor plan, x and z
	away   bool
}

func newGalleryLoad(blocks []Block) *galleryLoad {
	g := &galleryLoad{lo: mgl32.Vec2{math.MaxFloat32, math.MaxFloat32}, hi: mgl32.Vec2{-math.MaxFloat32, -math.MaxFloat32}}
	for _, b := range blocks {
		if b.Room != uuid.MustParse(galleryGUID) {
			continue
		}
		g.blocks = append(g.blocks, b)
		for _, a := range [2]int{0, 2} {
			k := a / 2
			g.lo[k] = min(g.lo[k], b.Center[a]-b.Size[a]/2)
			g.hi[k] = max(g.hi[k], b.Center[a]+b.Size[a]/2)
		}
	}
	if len(g.blocks) == 0 {
		return nil
	}
	return g
}

// distance is how far p is from the gallery's floor plan.
func (g *galleryLoad) distance(p mgl32.Vec3) float32 {
	dx := max(g.lo[0]-p[0], 0, p[0]-g.hi[0])
	dz := max(g.lo[1]-p[2], 0, p[2]-g.hi[1])
	return float32(math.Hypot(float64(dx), float64(dz)))
}

// GalleryResident reports whether the gallery's bodies and board scripts
// are loaded. Sessions that do not stream keep it loaded.
func (s *Session) GalleryResident() bool { return s.gallery == nil || !s.gallery.away }

// galleryAtRest holds when no board is chasing and the gate is still:
// unloading then stops nothing halfway. (The gate's counter runs while
// unloaded, but its body is placed only on load.)
func (s *Session) galleryAtRest() bool {
	g := s.hall.Gallery
	for i := range g.Dial {
		goal := 0
		if g.Dial[i] == Pattern(i) {
			goal = 8
		}
		if g.Wait[i] != 0 || g.Columns[i] != goal {
			return false
		}
	}
	return g.Gate == 0 && !s.hall.Pumps || g.Gate == 60 && s.hall.Pumps
}

func (s *Session) updateGallery() error {
	g := s.gallery
	if g == nil {
		return nil
	}
	d := g.distance(s.Position())
	switch {
	case g.away && d < galleryReload:
		if err := s.installBodies(g.blocks); err != nil {
			return err
		}
		s.objects().Propagate()
		g.away = false
		s.startBoards()
	case !g.away && d > galleryLeave && s.galleryAtRest():
		// Keep the floor under the tender, including its capsule at
		// the threshold. A pending route alone does not pin the room.
		if hubCell(s.TenderPosition()).X < 0 {
			return nil
		}
		// The board scripts end on their next tick: their owners are gone.
		if err := s.releaseBodies(g.blocks); err != nil {
			return err
		}
		g.away = true
	}
	return nil
}
