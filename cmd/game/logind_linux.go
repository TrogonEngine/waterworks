package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/trogonengine/waterworks/cmd/internal/dbus"
)

// inhibitWho names the game in logind's list of inhibitors.
const inhibitWho = "The Waterworks"

// inhibitShutdown takes a logind delay lock on shutdown and sleep, held
// until the returned closer is closed. Without a system bus or logind it
// returns an error and the save goes ahead unprotected (§15.6: the
// atomic write still leaves the old or the new save).
func inhibitShutdown(why string) (io.Closer, error) {
	c, err := dbus.DialSystem(500 * time.Millisecond)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	m, err := c.Call("org.freedesktop.login1", "/org/freedesktop/login1", "org.freedesktop.login1.Manager", "Inhibit",
		"shutdown:sleep", inhibitWho, why, "delay")
	if err != nil {
		return nil, err
	}
	if len(m.FDs) != 1 {
		dbus.CloseFDs(m.FDs)
		return nil, fmt.Errorf("logind: Inhibit returned %d descriptors", len(m.FDs))
	}
	return os.NewFile(uintptr(m.FDs[0]), "logind-inhibit"), nil
}
