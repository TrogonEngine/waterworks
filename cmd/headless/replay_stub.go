//go:build !dev

package main

import "flag"

func addReplayFlags(*flag.FlagSet) func() (bool, error) {
	return func() (bool, error) { return false, nil }
}
