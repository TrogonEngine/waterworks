//go:build race

package main

// raceDetector is true under -race, which slows the software rasterizer
// about tenfold.
const raceDetector = true
