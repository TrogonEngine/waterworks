package session_test

import (
	"math"
	"strings"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func advance(t *testing.T, s *session.Session, n int, f session.Frame) {
	t.Helper()
	for range n {
		f.Tick = s.Tick() + 1
		if err := s.Step(f); err != nil {
			t.Fatal(err)
		}
	}
}
func poweredHall(t *testing.T) *session.Session {
	t.Helper()
	s := start(t, settings.Defaults("en"))
	advance(t, s, 56, session.Frame{Forward: 1, Run: true})
	advance(t, s, 40, session.Frame{Right: 1, Run: true})
	advance(t, s, 1, session.Frame{Yaw: math.Pi / 2})
	if !s.CanPull() {
		t.Fatalf("breaker out of reach at %v", s.Position())
	}
	advance(t, s, 1, session.Frame{Interact: true})
	advance(t, s, 20, session.Frame{})
	if s.Hall().Powered {
		t.Fatal("early breaker event")
	}
	c, err := s.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	advance(t, s, 1, session.Frame{})
	if !s.Hall().Powered {
		t.Fatal("breaker did not switch at tick 22")
	}
	hash := s.Hash()
	if err := s.Restore(c); err != nil {
		t.Fatal(err)
	}
	advance(t, s, 1, session.Frame{})
	if hash != s.Hash() {
		t.Fatal("breaker restore diverged")
	}
	advance(t, s, 1, session.Frame{Yaw: -math.Pi / 2})
	advance(t, s, 40, session.Frame{Right: -1, Run: true})
	return s
}

func TestEntryDoor(t *testing.T) {
	t.Run("refgame.r1.door", func(t *testing.T) {
		unpowered := start(t, settings.Defaults("en"))
		advance(t, unpowered, 180, session.Frame{Forward: 1, Run: true})
		if !unpowered.Hall().OnPlate || unpowered.Hall().Door != 0 || unpowered.Position()[2] < -3.61 {
			t.Fatal("unpowered", unpowered.Hall(), unpowered.Position())
		}
		s := poweredHall(t)
		for range 30 {
			advance(t, s, 1, session.Frame{Forward: 1, Run: true})
			if s.Hall().OnPlate {
				break
			}
		}
		if !s.Hall().OnPlate || s.Hall().Door != 1 {
			t.Fatal("no trigger", s.Position(), s.Hall())
		}
		advance(t, s, 29, session.Frame{})
		c, err := s.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		advance(t, s, 29, session.Frame{})
		if s.Hall().Door != 59 {
			t.Fatal("early open")
		}
		advance(t, s, 1, session.Frame{})
		if s.Hall().Door != 60 || s.DoorPosition()[0] != 2.1 {
			t.Fatal("door travel", s.DoorPosition(), s.Hall())
		}
		hash := s.Hash()
		if err := s.Restore(c); err != nil {
			t.Fatal(err)
		}
		advance(t, s, 30, session.Frame{})
		if s.Hash() != hash {
			t.Fatal("slide restore diverged")
		}
		advance(t, s, 14, session.Frame{Forward: -1, Run: true})
		advance(t, s, 245, session.Frame{})
		if s.Hall().Door != 0 {
			t.Fatal("door left open")
		}
	})
	t.Run("refgame.r1.door-crush", func(t *testing.T) {
		s := poweredHall(t)
		advance(t, s, 22, session.Frame{Forward: 1, Run: true})
		advance(t, s, 60, session.Frame{})
		advance(t, s, 17, session.Frame{Forward: 1, Run: true})
		if math.Abs(float64(s.Position()[2]+3.95)) > .1 {
			t.Fatal("missed threshold", s.Position())
		}
		for range 300 {
			advance(t, s, 1, session.Frame{})
			if s.DoorPosition()[0]-1-s.Position()[0] < .3 || s.Position()[1] < -.01 {
				t.Fatal("unsafe doorway", s.Tick(), s.Position())
			}
		}
	})
}

func atStair(t *testing.T) *session.Session {
	t.Helper()
	s := poweredHall(t)
	advance(t, s, 22, session.Frame{Forward: 1, Run: true})
	advance(t, s, 60, session.Frame{})
	advance(t, s, 48, session.Frame{Forward: 1, Run: true})
	if p := s.Position(); p[2] > -5 || p[1] < -.05 {
		t.Fatalf("threshold: %v", p)
	}
	return s
}

func TestSluiceLanes(t *testing.T) {
	for _, lane := range []struct {
		name           string
		side, distance float32
		run            bool
		mutation       string
	}{
		{"stairs/run=false", -1, 16.7, false, ""},
		{"stairs/run=true", -1, 16.7, true, ""},
		{"ramps/run=false", 1, 20.1, false, ""},
		{"ramps/run=true", 1, 20.1, true, ""},
		{"stairs/risers-40", -1, 16.7, true, "risers-40"},
		{"stairs/snap-half", -1, 16.7, true, "snap-half"},
	} {
		t.Run("refgame.r2."+lane.name, func(t *testing.T) {
			s := atStair(t)
			run := lane.run
			if lane.mutation != "" {
				s.MutateSluiceForTest(t, lane.mutation)
			}
			advance(t, s, 19, session.Frame{Right: lane.side, Run: true})
			start := s.Position()[2]
			speed := float32(1.6)
			if run {
				speed = 4.5
			}
			for _, dir := range []float32{1, -1} {
				target := lane.distance
				if dir < 0 {
					target = -start
				}
				limit := int(1.2 * 60 * float32(math.Abs(float64(s.Position()[2]+target))) / speed)
				var ticks, grounded, lastStep, maxGap, falls int
				seen := make(map[string]bool)
				for range limit {
					advance(t, s, 1, session.Frame{Forward: dir, Run: run})
					ticks++
					if s.OnFloor() {
						grounded++
					}
					maxGap = max(maxGap, ticks-lastStep)
					if s.Hall().Motion.Footstep != 0 {
						lastStep = ticks
					}
					if lane.side < 0 {
						if run && dir > 0 && s.Falling() {
							falls++
						}
						p := s.Position()
						for _, b := range s.Blocks() {
							if strings.HasPrefix(b.Name, "stair ") && math.Abs(float64(p[2]-b.Center[2])) < float64(b.Size[2]/2)-.0001 {
								seen[b.Name] = true
								if p[1]+.001 < b.Center[1]+b.Size[1]/2 {
									t.Fatalf("below %s at %v", b.Name, p)
								}
							}
						}
					}
					if (s.Position()[2]+target)*dir <= 0 {
						break
					}
				}
				t.Logf("direction %.0f %d/%d ticks grounded %d, max step gap %d, falling %d", dir, ticks, limit, grounded, maxGap, falls)
				if lane.side < 0 && len(seen) != 25 {
					t.Fatalf("crossed %d of 25 stair treads", len(seen))
				}
				if lane.mutation != "" {
					if falls == 0 || grounded*100 >= 99*ticks || s.Position()[2] > -target {
						t.Fatal("expected loss of floor contact during full descent")
					}
					return
				}
				if lane.side > 0 && grounded*100 < 98*ticks || lane.side < 0 && dir > 0 && run && (falls != 0 || grounded*100 < 99*ticks || lastStep == 0 || maxGap > 30) {
					t.Fatal("floor contact or footstep gap")
				}
				y := float32(-4.5)
				if dir < 0 {
					y = 0
				}
				if p := s.Position(); (p[2]+target)*dir > 0 || math.Abs(float64(p[1]-y)) > .05 {
					t.Fatalf("target %.2f running %v, stopped at %v", target, run, p)
				}
			}
		})
	}
}

// Restart twice at the same tick, then compare every intermediate tick.
// A duplicate coroutine can reach the same endpoint too early.
func TestScriptRestartFromComponentState(t *testing.T) {
	s := start(t, settings.Defaults("en"))
	compare := func(n int) {
		t.Helper()
		cp, err := s.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		before := s.Hash()
		hashes := make([]uint64, n)
		for i := range hashes {
			advance(t, s, 1, session.Frame{})
			hashes[i] = s.Hash()
		}
		for range 2 {
			if err := s.Restore(cp); err != nil {
				t.Fatal(err)
			}
			if s.Hash() != before {
				t.Fatal("restart changed state")
			}
		}
		for i, want := range hashes {
			advance(t, s, 1, session.Frame{})
			if s.Hash() != want {
				t.Fatalf("diverged at %d after %d ticks", s.Tick(), i+1)
			}
		}
	}
	advance(t, s, 56, session.Frame{Forward: 1, Run: true})
	advance(t, s, 40, session.Frame{Right: 1, Run: true})
	advance(t, s, 1, session.Frame{Yaw: math.Pi / 2})
	advance(t, s, 14, session.Frame{Interact: true})
	if s.Hall().Lever != 14 || s.Hall().Powered {
		t.Fatal("breaker not mid-action")
	}
	compare(40)
	advance(t, s, 1, session.Frame{Yaw: -math.Pi / 2})
	advance(t, s, 40, session.Frame{Right: -1, Run: true})
	advance(t, s, 22, session.Frame{Forward: 1, Run: true})
	if s.Hall().Door <= 0 || s.Hall().Door >= 60 {
		t.Fatal("door not mid-slide")
	}
	compare(65)
	advance(t, s, 20, session.Frame{Forward: -1, Run: true})
	if s.Hall().OnPlate || s.Hall().Delay <= 0 || s.Hall().Delay >= 180 {
		t.Fatal("door not holding")
	}
	compare(250)
	if s.Hall().Door != 0 {
		t.Fatal("door did not close")
	}
}

func TestSluiceDrainAndLimits(t *testing.T) {
	for _, lane := range []struct {
		name     string
		x        float32
		mutation string
	}{
		{"refgame.r2.ramps/drain40", 2.25, ""},
		{"refgame.r2.limits/chute50", -2.4, ""},
		{"refgame.r2.limits/step30", -1.2, ""},
		{"refgame.r2.limits/ledge45", -.2, ""},
		{"refgame.r2.limits/ledge45-near-steps", -.3, ""},
		{"refgame.r2.ramps/max-slope-30", 2.25, "max-slope-30"},
		{"refgame.r2.limits/step-height-50", -.2, "step-height-50"},
	} {
		t.Run(lane.name, func(t *testing.T) {
			s := atStair(t)
			pilot := autopilot.Pilot{Session: s, Step: s.Step}
			side := float32(-1.2)
			if lane.x > 0 {
				side = 2.25
			}
			for _, pt := range [][2]float32{{side, -6.45}, {side, -20.45}, {lane.x, -20.45}} {
				if err := pilot.Walk(pt[0], pt[1], true, 500); err != nil {
					t.Fatal(err)
				}
			}
			if lane.mutation != "" {
				s.MutateSluiceForTest(t, lane.mutation)
			}
			start := s.Position()
			highest := start[1]
			grounded, ticks := 0, 0
			for range 300 {
				advance(t, s, 1, session.Frame{Forward: 1, Run: true})
				ticks++
				if s.OnFloor() {
					grounded++
				}
				p := s.Position()
				highest = max(highest, p[1])
				if lane.x > 0 && p[2] < -22.4 || lane.x == -1.2 && p[2] < -23.3 {
					break
				}
			}
			p := s.Position()
			t.Logf("%v to %v gain %.3f grounded %d/%d", start, p, highest-start[1], grounded, ticks)
			switch lane.x {
			case 2.25:
				climbed := p[2] <= -22.4 && p[1] >= -3.75
				if lane.mutation != "" {
					if climbed || highest-start[1] >= .3 {
						t.Fatal("30 degree slope limit should reject drain")
					}
				} else if !climbed || grounded*100 < 98*ticks {
					t.Fatal("drain climb")
				}
			case -2.4:
				if ticks != 300 || highest-start[1] >= .3 || p[2] < -22.5 || p[2] > -21.8 {
					t.Fatal("climbed chute")
				}
			case -1.2:
				if p[1] < -3.35 || p[2] > -23.3 {
					t.Fatal("failed to climb steps")
				}
			case -.2, -.3:
				// At x=-.3 the capsule also grazes a neighbouring stair.
				// Both paths must stop a radius short of the 45 cm block.
				if lane.mutation != "" {
					if highest-start[1] < .44 || p[2] > -22.4 {
						t.Fatal("50 cm step height should clear 45 cm block")
					}
				} else if math.Abs(float64(p[2]+22.1)) > .02 || highest-start[1] > .1 || math.Abs(float64(p[1]-start[1])) > .01 {
					t.Fatal("did not stop at ledge")
				}
			}
		})
	}
}
