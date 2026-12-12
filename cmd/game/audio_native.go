//go:build windows || (android && arm64) || (((linux && !android) || darwin || (freebsd && gogpu_pulse)) && (amd64 || arm64))

package main

import (
	"github.com/trogonengine/core/contracts/audio"
	"github.com/trogonengine/trogon/plugins/audio/gogpu"
)

func playbackDevice() audio.Device { return gogpu.New() }
