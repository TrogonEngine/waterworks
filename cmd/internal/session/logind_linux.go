package session

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/trogonengine/waterworks/cmd/internal/dbus"
)

const (
	logind       = "org.freedesktop.login1"
	logindPath   = "/org/freedesktop/login1"
	manager      = logind + ".Manager"
	sessionIface = logind + ".Session"
	properties   = "org.freedesktop.DBus.Properties"
	callTimeout  = 2 * time.Second
)

// watchLogind follows logind's signals until ctx ends or the connection
// fails. Without a session (some systems run none for the desktop), only
// sleep is followed.
func (p *Plugin) watchLogind(ctx context.Context) error {
	c, err := dbus.DialSystem(callTimeout)
	if err != nil {
		return err
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()

	if err := c.AddMatch("type='signal',sender='" + logind + "',path='" + logindPath + "',interface='" + manager + "',member='PrepareForSleep'"); err != nil {
		return err
	}
	session, err := findSession(c)
	if err != nil {
		p.log.Info("session: lock signals unavailable", "err", err)
	} else {
		from := "type='signal',sender='" + logind + "',path='" + session + "',"
		for _, rule := range []string{
			from + "interface='" + sessionIface + "',member='Lock'",
			from + "interface='" + sessionIface + "',member='Unlock'",
			from + "interface='" + properties + "',member='PropertiesChanged'",
		} {
			if err := c.AddMatch(rule); err != nil {
				return err
			}
		}
	}
	p.mu.Lock()
	p.stats.Logind = true
	p.mu.Unlock()

	// A property read returns the current value, even for an older signal.
	// Keep the last state reported by either source so a quick unlock can
	// clear a Lock even when no Get ever saw LockedHint set to true.
	locked := false
	for {
		if err := c.SetDeadline(time.Time{}); err != nil {
			return err
		}
		m, err := c.NextSignal()
		if err != nil {
			return err
		}
		switch {
		case m.Member == "PrepareForSleep" && m.Interface == manager:
			d := dbus.Decoder{B: m.Body}
			start := d.Bool()
			if d.Failed() {
				return fmt.Errorf("session: bad PrepareForSleep signal")
			}
			p.setAsleep(start)
		case session == "" || m.Path != session:
		case m.Member == "Lock":
			locked = true
			p.setLocked(true)
		case m.Member == "Unlock":
			locked = false
			p.setLocked(false)
		case m.Member == "PropertiesChanged":
			// Desktops lock and unlock by themselves and only set this
			// property: the Unlock signal never comes after the user
			// types the password.
			_ = c.SetDeadline(time.Now().Add(callTimeout))
			now, err := lockedHint(c, session)
			if err != nil {
				return err
			}
			if now != locked {
				locked = now
				p.setLocked(now)
			}
		}
	}
}

// findSession returns the object path of the session XDG_SESSION_ID names.
// Without one, or when that session has ended, it is the caller's own
// session or the user's graphical one: desktops start programs from the
// user's service manager, outside any session.
func findSession(c *dbus.Conn) (path string, err error) {
	ids := []string{"auto"}
	if id := os.Getenv("XDG_SESSION_ID"); id != "" {
		ids = []string{id, "auto"}
	}
	for _, id := range ids {
		var m dbus.Message
		if m, err = c.Call(logind, logindPath, manager, "GetSession", id); err != nil {
			continue
		}
		dbus.CloseFDs(m.FDs)
		d := dbus.Decoder{B: m.Body}
		path = d.String()
		if d.Failed() || m.Sig != "o" {
			return "", fmt.Errorf("session: bad GetSession reply")
		}
		return path, nil
	}
	return "", err
}

func lockedHint(c *dbus.Conn, session string) (bool, error) {
	m, err := c.Call(logind, session, properties, "Get", sessionIface, "LockedHint")
	if err != nil {
		return false, err
	}
	dbus.CloseFDs(m.FDs)
	d := dbus.Decoder{B: m.Body}
	typ := d.Signature()
	v := d.Bool()
	if typ != "b" || d.Failed() {
		return false, fmt.Errorf("session: bad LockedHint reply")
	}
	return v, nil
}
