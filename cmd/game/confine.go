package main

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/waterworks/game/session"
)

// The browser build has rooms 1 to 3 (§16.7). Their doors to the yard,
// the gallery, the store, the map room and the depot lie on this box's
// sides, in x and z.
var firstRooms = [2]mgl32.Vec2{{-11.6, -44}, {11, 3.9}}

// within drops the part of a frame's movement that would leave box. Only
// the input changes, so a recording or a save replays it like any other.
func within(box [2]mgl32.Vec2, at mgl32.Vec3, yaw float32, f session.Frame) (session.Frame, bool) {
	sin, cos := math.Sincos(float64(yaw + f.Yaw))
	s, c := float32(sin), float32(cos)
	move := mgl32.Vec2{f.Right*c + f.Forward*s, f.Right*s - f.Forward*c}
	stopped := false
	for i, p := range [2]float32{at[0], at[2]} {
		if p >= box[1][i] && move[i] > 0 || p <= box[0][i] && move[i] < 0 {
			move[i], stopped = 0, true
		}
	}
	if stopped {
		f.Right, f.Forward = move[0]*c+move[1]*s, move[0]*s-move[1]*c
	}
	return f, stopped
}
