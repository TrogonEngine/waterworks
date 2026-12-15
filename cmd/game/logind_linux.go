package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A minimal D-Bus client for the one call the game makes on the system
// bus: logind's Inhibit, which returns a file descriptor that holds a
// shutdown and sleep delay lock until it is closed (§15.6: the game holds
// a logind delay lock while it writes a save). It speaks the wire
// protocol directly so the release binary links no D-Bus library.

type dbusConn struct {
	c      *net.UnixConn
	serial uint32
}

func systemBusPath() string {
	addr := os.Getenv("DBUS_SYSTEM_BUS_ADDRESS")
	for part := range strings.SplitSeq(addr, ";") {
		if p, ok := strings.CutPrefix(part, "unix:path="); ok {
			if i := strings.IndexByte(p, ','); i >= 0 {
				p = p[:i]
			}
			return p
		}
	}
	return "/run/dbus/system_bus_socket"
}

func dialSystemBus(timeout time.Duration) (*dbusConn, error) {
	raw, err := net.DialTimeout("unix", systemBusPath(), timeout)
	if err != nil {
		return nil, err
	}
	c := &dbusConn{c: raw.(*net.UnixConn)}
	_ = c.c.SetDeadline(time.Now().Add(timeout))
	if err := c.auth(); err != nil {
		c.c.Close()
		return nil, err
	}
	if _, _, err := c.call("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "Hello", "", nil); err != nil {
		c.c.Close()
		return nil, err
	}
	return c, nil
}

func (c *dbusConn) Close() error { return c.c.Close() }

func (c *dbusConn) line() (string, error) {
	var b []byte
	one := make([]byte, 1)
	for len(b) < 512 {
		if _, err := io.ReadFull(c.c, one); err != nil {
			return "", err
		}
		b = append(b, one[0])
		if bytes.HasSuffix(b, []byte("\r\n")) {
			return string(b[:len(b)-2]), nil
		}
	}
	return "", errors.New("dbus: auth line too long")
}

func (c *dbusConn) auth() error {
	uid := hex.EncodeToString([]byte(strconv.Itoa(os.Getuid())))
	if _, err := c.c.Write([]byte("\x00AUTH EXTERNAL " + uid + "\r\n")); err != nil {
		return err
	}
	if l, err := c.line(); err != nil || !strings.HasPrefix(l, "OK ") {
		return fmt.Errorf("dbus: auth: %q %v", l, err)
	}
	if _, err := c.c.Write([]byte("NEGOTIATE_UNIX_FD\r\n")); err != nil {
		return err
	}
	if l, err := c.line(); err != nil || l != "AGREE_UNIX_FD" {
		return fmt.Errorf("dbus: no fd passing: %q %v", l, err)
	}
	_, err := c.c.Write([]byte("BEGIN\r\n"))
	return err
}

// msg is a little-endian D-Bus message builder with alignment.
type msg struct{ b []byte }

func (m *msg) pad(n int) {
	for len(m.b)%n != 0 {
		m.b = append(m.b, 0)
	}
}
func (m *msg) u32(v uint32) { m.pad(4); m.b = binary.LittleEndian.AppendUint32(m.b, v) }
func (m *msg) str(s string) { m.u32(uint32(len(s))); m.b = append(append(m.b, s...), 0) }
func (m *msg) sig(s string) { m.b = append(append(append(m.b, byte(len(s))), s...), 0) }
func (m *msg) field(code byte, typ, v string) {
	m.pad(8)
	m.b = append(m.b, code)
	m.sig(typ)
	if typ == "g" {
		m.sig(v)
	} else {
		m.str(v)
	}
}

// call sends a method call with a body of strings and returns the reply
// body, its signature and any file descriptors that came with it.
func (c *dbusConn) call(dest, path, iface, member, sig string, args []string) ([]byte, []int, error) {
	c.serial++
	var body msg
	for _, a := range args {
		body.str(a)
	}
	var h msg
	h.b = []byte{'l', 1, 0, 1}
	h.u32(uint32(len(body.b)))
	h.u32(c.serial)
	h.u32(0) // header field array length, patched below
	start := len(h.b)
	h.field(1, "o", path)
	h.field(2, "s", iface)
	h.field(3, "s", member)
	h.field(6, "s", dest)
	if sig != "" {
		h.field(8, "g", sig)
	}
	binary.LittleEndian.PutUint32(h.b[12:], uint32(len(h.b)-start))
	h.pad(8)
	if _, err := c.c.Write(append(h.b, body.b...)); err != nil {
		return nil, nil, err
	}
	for {
		typ, replyTo, rsig, rbody, fds, err := c.read()
		if err != nil {
			return nil, nil, err
		}
		if replyTo != c.serial {
			closeFDs(fds)
			continue
		}
		if typ == 3 {
			closeFDs(fds)
			return nil, nil, fmt.Errorf("dbus: %s.%s failed: %s", iface, member, firstString(rbody))
		}
		_ = rsig
		return rbody, fds, nil
	}
}

func closeFDs(fds []int) {
	for _, fd := range fds {
		_ = syscall.Close(fd)
	}
}

func firstString(b []byte) string {
	if len(b) < 4 {
		return ""
	}
	n := binary.LittleEndian.Uint32(b)
	if uint64(n)+4 > uint64(len(b)) {
		return ""
	}
	return string(b[4 : 4+n])
}

// read reads one message: its type, the serial it replies to, its body
// signature and body, and the file descriptors passed with it.
func (c *dbusConn) read() (typ byte, replyTo uint32, sig string, body []byte, fds []int, err error) {
	head := make([]byte, 16)
	oob := make([]byte, syscall.CmsgSpace(4*8))
	got, oobn := 0, 0
	for got < len(head) {
		n, on, _, _, err := c.c.ReadMsgUnix(head[got:], oob[oobn:])
		if err != nil {
			return 0, 0, "", nil, fds, err
		}
		got += n
		if on > 0 {
			fds = append(fds, parseRights(oob[oobn:oobn+on])...)
		}
	}
	if head[0] != 'l' {
		return 0, 0, "", nil, fds, errors.New("dbus: big-endian message")
	}
	bodyLen := binary.LittleEndian.Uint32(head[4:])
	fieldsLen := binary.LittleEndian.Uint32(head[12:])
	if bodyLen > 1<<20 || fieldsLen > 1<<16 {
		return 0, 0, "", nil, fds, errors.New("dbus: message too large")
	}
	rest := int((fieldsLen+7)&^7) + int(bodyLen)
	buf := make([]byte, rest)
	for got := 0; got < rest; {
		n, on, _, _, err := c.c.ReadMsgUnix(buf[got:], oob)
		if err != nil {
			return 0, 0, "", nil, fds, err
		}
		got += n
		if on > 0 {
			fds = append(fds, parseRights(oob[:on])...)
		}
	}
	fields := buf[:fieldsLen]
	for i := 0; i+4 <= len(fields); {
		i = (i + 7) &^ 7
		if i+3 > len(fields) {
			break
		}
		code, slen := fields[i], int(fields[i+1])
		if i+2+slen+1 > len(fields) {
			break
		}
		vt := string(fields[i+2 : i+2+slen])
		j := i + 2 + slen + 1
		switch vt {
		case "u":
			j = (j + 3) &^ 3
			if j+4 > len(fields) {
				return 0, 0, "", nil, fds, errors.New("dbus: bad header")
			}
			if code == 5 {
				replyTo = binary.LittleEndian.Uint32(fields[j:])
			}
			j += 4
		case "g":
			if j >= len(fields) || j+1+int(fields[j])+1 > len(fields) {
				return 0, 0, "", nil, fds, errors.New("dbus: bad header")
			}
			if code == 8 {
				sig = string(fields[j+1 : j+1+int(fields[j])])
			}
			j += 1 + int(fields[j]) + 1
		default: // "s" and "o"
			j = (j + 3) &^ 3
			if j+4 > len(fields) {
				return 0, 0, "", nil, fds, errors.New("dbus: bad header")
			}
			n := int(binary.LittleEndian.Uint32(fields[j:]))
			j += 4 + n + 1
		}
		i = j
	}
	return head[1], replyTo, sig, buf[(fieldsLen+7)&^7:], fds, nil
}

func parseRights(oob []byte) []int {
	msgs, err := syscall.ParseSocketControlMessage(oob)
	if err != nil {
		return nil
	}
	var fds []int
	for _, m := range msgs {
		if r, err := syscall.ParseUnixRights(&m); err == nil {
			fds = append(fds, r...)
		}
	}
	return fds
}

// inhibitWho names the game in logind's list of inhibitors.
const inhibitWho = "The Waterworks"

// inhibitShutdown takes a logind delay lock on shutdown and sleep, held
// until the returned closer is closed. Without a system bus or logind it
// returns an error and the save goes ahead unprotected (§15.6: the
// atomic write still leaves the old or the new save).
func inhibitShutdown(why string) (io.Closer, error) {
	c, err := dialSystemBus(500 * time.Millisecond)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_, fds, err := c.call("org.freedesktop.login1", "/org/freedesktop/login1", "org.freedesktop.login1.Manager", "Inhibit", "ssss",
		[]string{"shutdown:sleep", inhibitWho, why, "delay"})
	if err != nil {
		return nil, err
	}
	if len(fds) != 1 {
		closeFDs(fds)
		return nil, fmt.Errorf("logind: Inhibit returned %d descriptors", len(fds))
	}
	return os.NewFile(uintptr(fds[0]), "logind-inhibit"), nil
}
