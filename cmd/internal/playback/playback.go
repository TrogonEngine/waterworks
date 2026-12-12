//go:build dev

// Package playback verifies a Waterworks recording without loading a
// local user profile, graphics adapter or physical input devices.
package playback

import (
	"fmt"
	"github.com/trogonengine/waterworks/game/session"
	"os"
)

func Run(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	result, err := session.Replay(file)
	if err != nil {
		return err
	}
	fmt.Printf("replay ticks=%d hash=%016x\n", result.Ticks, result.Hash)
	return nil
}
