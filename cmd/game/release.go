//go:build !dev

package main

import (
	"flag"
	"io/fs"
	"time"

	"github.com/trogonengine/trogon/core"
	diag "github.com/trogonengine/trogon/diagnostics"
	audio "github.com/trogonengine/trogon/mixer"
	"github.com/trogonengine/trogon/render/window"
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

func (*development) screens() (files fs.FS, every time.Duration) { return ownScreens(), 0 }

func (*development) seed() uint64 { return 1 }

func (*development) window(*window.Config, *settings.Preferences) {}

// observe turns hitch reports off: they are a developer's files, and
// nothing would ever remove a player's.
func (*development) observe(c *diag.Config, _ *window.Plugin) { c.HitchThreshold = -1 }

func (*development) benchmarking() bool { return false }
func (*development) scripted() bool     { return false }
func (*development) swapped() error     { return nil }

func (*development) startMusic(*core.TaskGroup) error { return nil }
func (*development) playMusic(*audio.Mixer)           {}

func (*development) campaignEnabled() bool { return true }
