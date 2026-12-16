package dbustest

import (
	"bufio"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/waterworks/cmd/internal/dbus"
)

// SessionPath is the object path of the fake's only session.
const SessionPath = "/org/freedesktop/login1/session/_37"

// StaleSession is the ID of a session the fake says has ended.
const StaleSession = "stale"

// Logind is the fake bus. It tells every client that its session is the one
// at [SessionPath].
type Logind struct {
	t  testing.TB
	ln *net.UnixListener

	mu        sync.Mutex
	conns     map[*net.UnixConn][]string // match rules
	locked    bool
	noSession bool
}

// Start serves the fake and points DBUS_SYSTEM_BUS_ADDRESS at it for the
// rest of the test.
func Start(t testing.TB) *Logind {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bus")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l := &Logind{t: t, ln: ln, conns: map[*net.UnixConn][]string{}}
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", "unix:path="+path)
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			c, err := ln.AcceptUnix()
			if err != nil {
				return
			}
			l.mu.Lock()
			l.conns[c] = nil
			l.mu.Unlock()
			wg.Go(func() { l.serve(c) })
		}
	})
	t.Cleanup(func() {
		ln.Close()
		l.Disconnect()
		wg.Wait()
	})
	return l
}

// NoSession makes GetSession fail, as for a process outside any session.
func (l *Logind) NoSession() { l.mu.Lock(); l.noSession = true; l.mu.Unlock() }

// Disconnect closes every client's connection.
func (l *Logind) Disconnect() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for c := range l.conns {
		c.Close()
	}
}

// WaitMatches waits until a client has subscribed with n match rules.
func (l *Logind) WaitMatches(n int) []string {
	l.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		l.mu.Lock()
		for _, rules := range l.conns {
			if len(rules) >= n {
				l.mu.Unlock()
				return rules
			}
		}
		l.mu.Unlock()
	}
	l.t.Fatalf("no client added %d match rules", n)
	return nil
}

// PrepareForSleep signals that the system is about to sleep, or has woken.
func (l *Logind) PrepareForSleep(start bool) {
	var b dbus.Encoder
	b.Bool(start)
	l.emit(dbus.Message{Path: "/org/freedesktop/login1", Interface: "org.freedesktop.login1.Manager", Member: "PrepareForSleep", Sig: "b", Body: b.B})
}

// Lock signals a lock request and Unlock an unlock request, as `loginctl
// lock-session` and `unlock-session` do, for the session at path.
func (l *Logind) Lock(path string) {
	l.emit(dbus.Message{Path: path, Interface: "org.freedesktop.login1.Session", Member: "Lock"})
}

// Unlock is the opposite of [Logind.Lock].
func (l *Logind) Unlock(path string) {
	l.emit(dbus.Message{Path: path, Interface: "org.freedesktop.login1.Session", Member: "Unlock"})
}

// SetLockedHint sets the property a lock screen sets when it appears and
// when the user has unlocked it.
func (l *Logind) SetLockedHint(locked bool) {
	l.mu.Lock()
	l.locked = locked
	l.mu.Unlock()
	var b dbus.Encoder
	b.String("org.freedesktop.login1.Session")
	b.Uint32(0) // the fake names no changed property
	b.Pad(8)
	b.Uint32(0)
	l.emit(dbus.Message{Path: SessionPath, Interface: "org.freedesktop.DBus.Properties", Member: "PropertiesChanged", Sig: "sa{sv}as", Body: b.B})
}

// emit sends a signal to every client with a rule that names its member.
func (l *Logind) emit(m dbus.Message) {
	m.Type, m.Serial, m.Sender = dbus.TypeSignal, 1, ":1.1"
	raw := m.Marshal()
	l.mu.Lock()
	defer l.mu.Unlock()
	for c, rules := range l.conns {
		for _, r := range rules {
			if matches(r, m) {
				_, _ = c.Write(raw)
				break
			}
		}
	}
}

// matches applies the keys of a match rule the fake knows.
func matches(rule string, m dbus.Message) bool {
	for part := range strings.SplitSeq(rule, ",") {
		k, v, _ := strings.Cut(part, "=")
		v = strings.Trim(v, "'")
		switch k {
		case "member":
			if v != m.Member {
				return false
			}
		case "interface":
			if v != m.Interface {
				return false
			}
		case "path":
			if v != m.Path {
				return false
			}
		}
	}
	return true
}

func (l *Logind) serve(c *net.UnixConn) {
	defer func() {
		l.mu.Lock()
		delete(l.conns, c)
		l.mu.Unlock()
		c.Close()
	}()
	// The client waits for each answer before it sends more, except after
	// BEGIN, so only that line may have message bytes behind it.
	line := func() string {
		var b []byte
		one := make([]byte, 1)
		for !strings.HasSuffix(string(b), "\r\n") {
			if _, err := c.Read(one); err != nil {
				return ""
			}
			b = append(b, one[0])
		}
		return strings.TrimSpace(strings.TrimLeft(string(b), "\x00"))
	}
	w := bufio.NewWriter(c)
	for {
		l := line()
		switch {
		case l == "":
			return
		case strings.HasPrefix(l, "AUTH EXTERNAL "):
			w.WriteString("OK 0123456789abcdef0123456789abcdef\r\n")
		case l == "NEGOTIATE_UNIX_FD":
			w.WriteString("AGREE_UNIX_FD\r\n")
		case l == "BEGIN":
			l = ""
		default:
			w.WriteString("ERROR\r\n")
		}
		w.Flush()
		if l == "" {
			break
		}
	}
	for serial := uint32(1); ; serial++ {
		m, err := dbus.ReadMessage(c)
		if err != nil {
			return
		}
		if m.Type != dbus.TypeCall {
			continue
		}
		r := dbus.Message{Type: dbus.TypeReturn, Serial: serial, ReplyTo: m.Serial, Sender: ":1.1"}
		l.mu.Lock()
		l.reply(c, m, &r)
		_, err = c.Write(r.Marshal())
		l.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func (l *Logind) reply(c *net.UnixConn, m dbus.Message, r *dbus.Message) {
	args := dbus.Decoder{B: m.Body}
	var out dbus.Encoder
	fail := func(text string) {
		r.Type, r.Sig = dbus.TypeError, "s"
		out.String(text)
	}
	switch m.Interface + "." + m.Member {
	case "org.freedesktop.DBus.Hello":
		r.Sig = "s"
		out.String(":1.2")
	case "org.freedesktop.DBus.AddMatch":
		l.conns[c] = append(l.conns[c], args.String())
	case "org.freedesktop.login1.Manager.GetSession":
		if l.noSession || args.String() == StaleSession {
			fail("no session")
			break
		}
		r.Sig = "o"
		out.String(SessionPath)
	case "org.freedesktop.DBus.Properties.Get":
		iface, prop := args.String(), args.String()
		if m.Path != SessionPath || iface != "org.freedesktop.login1.Session" || prop != "LockedHint" {
			fail("no such property")
			break
		}
		r.Sig = "v"
		out.Signature("b")
		out.Bool(l.locked)
	default:
		fail("no such method " + m.Member)
	}
	r.Body = out.B
}
