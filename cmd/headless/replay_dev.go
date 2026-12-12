//go:build dev

package main

import (
	"errors"
	"flag"

	"github.com/trogonengine/waterworks/cmd/internal/playback"
)

func addReplayFlags(fs *flag.FlagSet) func() (bool, error) {
	scenario := fs.String("scenario", "", "run a Waterworks JSON scenario")
	path := fs.String("replay", "", "verify a Waterworks action recording")
	return func() (bool, error) {
		if *scenario != "" {
			if *path != "" {
				return true, errors.New("-scenario cannot be combined with -replay")
			}
			return true, playback.Scenario(*scenario, "")
		}
		if *path == "" {
			return false, nil
		}
		return true, playback.Run(*path)
	}
}
