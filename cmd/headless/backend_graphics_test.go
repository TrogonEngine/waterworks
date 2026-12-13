//go:build !nullbackend

package main

import "testing"

const pngBackend = "software"

func requirePixels(*testing.T) {}
