// Code generated from room3.batch.json by game/internal/gen. DO NOT EDIT.

package rooms

// PumpPosition returns the world position of pump loop i.
func PumpPosition(i int) [3]float32 {
	return [...][3]float32{
		{-6, -2.9, -34.4},
		{0, -2.9, -34.4},
		{6, -2.9, -34.4},
	}[i]
}

// PatrolPosition returns the world position of tender stop i.
func PatrolPosition(i int) [3]float32 {
	return [...][3]float32{
		{-6, -4.5, -31.4},
		{0, -4.5, -31.4},
		{6, -4.5, -31.4},
		{6, -4.5, -37.4},
		{0, -4.5, -37.4},
		{-6, -4.5, -37.4},
	}[i]
}
