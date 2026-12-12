//go:build !dev

package main

import (
	"flag"
	"io/fs"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/audio"
	"github.com/trogonengine/trogon/plugins/diag"
	"github.com/trogonengine/trogon/plugins/window"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type development struct{}

func (*development) flags(*flag.FlagSet)                            {}
func (*development) playback() (bool, error)                        { return false, nil }
func (*development) setup(*core.App, *client) error                 { return nil }
func (*development) step(s *session.Session, f session.Frame) error { return s.Step(f) }
func (*development) pseudo() bool                                   { return false }
func (*development) close() error                                   { return nil }

func (*development) catalogue(files fs.FS, locale string) (fs.FS, string) { return files, locale }

func (*development) seed() uint64 { return 1 }

func (*development) window(*window.Config, *settings.Preferences) {}
func (*development) observe(*diag.Config, *window.Plugin)         {}

func (*development) benchmarking() bool { return false }

func (*development) startMusic(*core.TaskGroup) error { return nil }
func (*development) playMusic(*audio.Mixer)           {}
