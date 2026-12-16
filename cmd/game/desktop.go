//go:build !js

package main

import "github.com/trogonengine/waterworks/game/session"

// What the browser build does differently (browser_js.go).

func (c *client) savePrefs() error { return c.prefs.Save(c.dir) }

func hostSilent() bool { return false }

func (*client) confine(f session.Frame) session.Frame { return f }
