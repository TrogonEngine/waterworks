//go:build race

package session

// raceDetector is true under -race, which slows the simulation about
// tenfold.
const raceDetector = true
