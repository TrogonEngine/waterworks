//go:build !dev && !js

package main

import "os"

// takeLock keeps a second copy of the game from the saves of this one. A
// browser has no such lock.
func (*development) takeLock(path string) (*os.File, error) { return lockInstance(path) }
