package dbus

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

// maxPending bounds the signals kept while a call waits for its reply.
const maxPending = 64

// Conn is a connection to the system bus. Its methods are for one goroutine
// at a time, except Close, which unblocks a pending read.
type Conn struct {
	c       *net.UnixConn
	serial  uint32
	pending []Message // signals that arrived during a call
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

// DialSystem connects to the system bus and registers on it. The timeout
// also becomes the connection's deadline; a caller that keeps the
// connection open clears it with [Conn.SetDeadline].
func DialSystem(timeout time.Duration) (*Conn, error) {
	raw, err := net.DialTimeout("unix", systemBusPath(), timeout)
	if err != nil {
		return nil, err
	}
	c := &Conn{c: raw.(*net.UnixConn)}
	_ = c.c.SetDeadline(time.Now().Add(timeout))
	if err := c.auth(); err != nil {
		c.c.Close()
		return nil, err
	}
	if _, err := c.Call("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "Hello"); err != nil {
		c.c.Close()
		return nil, err
	}
	return c, nil
}

// SetDeadline bounds every later read and write; the zero time removes the
// bound.
func (c *Conn) SetDeadline(t time.Time) error { return c.c.SetDeadline(t) }

// Close closes the connection.
func (c *Conn) Close() error { return c.c.Close() }

func (c *Conn) line() (string, error) {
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

func (c *Conn) auth() error {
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

// Call calls a method whose arguments are all strings and returns the
// reply, whose file descriptors the caller then owns. Signals that arrive
// before the reply are kept for [Conn.NextSignal].
func (c *Conn) Call(dest, path, iface, member string, args ...string) (Message, error) {
	c.serial++
	var body Encoder
	for _, a := range args {
		body.String(a)
	}
	call := Message{Type: TypeCall, Serial: c.serial, Path: path, Interface: iface, Member: member, Dest: dest, Sig: strings.Repeat("s", len(args)), Body: body.B}
	if _, err := c.c.Write(call.Marshal()); err != nil {
		return Message{}, err
	}
	for {
		m, err := c.read()
		if err != nil {
			return Message{}, err
		}
		if m.Type == TypeSignal && len(c.pending) < maxPending {
			CloseFDs(m.FDs)
			m.FDs = nil
			c.pending = append(c.pending, m)
			continue
		}
		if m.ReplyTo != c.serial || m.Type != TypeReturn && m.Type != TypeError {
			CloseFDs(m.FDs)
			continue
		}
		if m.Type == TypeError {
			CloseFDs(m.FDs)
			d := Decoder{B: m.Body}
			return Message{}, fmt.Errorf("dbus: %s.%s failed: %s", iface, member, d.String())
		}
		return m, nil
	}
}

// AddMatch subscribes to the signals rule selects.
func (c *Conn) AddMatch(rule string) error {
	_, err := c.Call("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "AddMatch", rule)
	return err
}

// NextSignal returns the next signal, waiting until the deadline or Close.
func (c *Conn) NextSignal() (Message, error) {
	if len(c.pending) > 0 {
		m := c.pending[0]
		c.pending = c.pending[1:]
		return m, nil
	}
	for {
		m, err := c.read()
		if err != nil {
			return Message{}, err
		}
		CloseFDs(m.FDs)
		m.FDs = nil
		if m.Type == TypeSignal {
			return m, nil
		}
	}
}

// CloseFDs closes the descriptors a message carried.
func CloseFDs(fds []int) {
	for _, fd := range fds {
		_ = syscall.Close(fd)
	}
}

func (c *Conn) read() (Message, error) { return ReadMessage(c.c) }

// ReadMessage reads one message and the file descriptors passed with it.
func ReadMessage(c *net.UnixConn) (m Message, err error) {
	defer func() {
		if err != nil {
			CloseFDs(m.FDs)
			m = Message{}
		}
	}()
	oob := make([]byte, syscall.CmsgSpace(4*8))
	fill := func(b []byte) error {
		for got := 0; got < len(b); {
			n, on, _, _, err := c.ReadMsgUnix(b[got:], oob)
			if err != nil {
				return err
			}
			got += n
			m.FDs = append(m.FDs, parseRights(oob[:on])...)
		}
		return nil
	}
	var head [16]byte
	if err := fill(head[:]); err != nil {
		return m, err
	}
	if head[0] != 'l' {
		return m, errors.New("dbus: big-endian message")
	}
	m.Type = head[1]
	bodyLen := binary.LittleEndian.Uint32(head[4:])
	m.Serial = binary.LittleEndian.Uint32(head[8:])
	fieldsLen := binary.LittleEndian.Uint32(head[12:])
	if bodyLen > maxBody || fieldsLen > maxFields {
		return m, errors.New("dbus: message too large")
	}
	padded := (fieldsLen + 7) &^ 7
	buf := make([]byte, padded+bodyLen)
	if err := fill(buf); err != nil {
		return m, err
	}
	m.Body = buf[padded:]
	return m, m.parseFields(buf[:fieldsLen])
}

func parseRights(oob []byte) []int {
	if len(oob) == 0 {
		return nil
	}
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
