package roomview

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/characters"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestFuseSocket(t *testing.T) {
	f, err := os.Open("../../../testdata/scenarios/refgame/fuse.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	sim, err := session.New(sc.Seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	keeper, err := characters.LoadKeeper()
	if err != nil {
		t.Fatal(err)
	}
	pose := make([]mgl32.Mat4, len(keeper.Rig.Joints))
	var ticks, steps int
	var worst float32
	pilot := autopilot.Pilot{Session: sim, Step: func(frame session.Frame) error {
		if err := sim.Step(frame); err != nil {
			return err
		}
		if sim.Hall().Motion.Footstep != 0 {
			steps++
		}
		if sim.Hall().Carrying {
			yaw, _ := sim.Angles()
			sim.KeeperPose(1, nil, pose)
			hand := handPosition(sim.Position(), mgl32.QuatRotate(-yaw, point{0, 1, 0}), sim.KeeperHand(1))
			fuse := world.IdentityTransform()
			poseFuse(&fuse, sim.Hall(), hand, mgl32.QuatRotate(-yaw, point{0, 1, 0}))
			drawn := handPosition(sim.Position(), mgl32.QuatRotate(-yaw, point{0, 1, 0}), pose[keeper.Hand])
			worst = max(worst, fuse.Position.Sub(sim.Hand()).Len(), drawn.Sub(fuse.Position).Len())
			ticks++
		}
		return nil
	}}
	if err := pilot.Run(sc, true); err != nil {
		t.Fatal(err)
	}
	if ticks < 1 || steps < 1 || !(worst <= 1e-4) {
		t.Fatal(ticks, steps, worst)
	}
	t.Logf("carried %d ticks, %d footfalls, max socket error %g m", ticks, steps, worst)
}
