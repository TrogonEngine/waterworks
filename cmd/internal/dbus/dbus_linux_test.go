package dbus_test

import (
	"encoding/binary"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/trogonengine/waterworks/cmd/internal/dbus"
	"github.com/trogonengine/waterworks/cmd/internal/dbus/dbustest"
)

func pipe(t *testing.T) (a, b *net.UnixConn) {
	t.Helper()
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: t.TempDir() + "/s", Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	a, err = net.DialUnix("unix", nil, ln.Addr().(*net.UnixAddr))
	if err != nil {
		t.Fatal(err)
	}
	b, err = ln.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

func TestMessageRoundTrip(t *testing.T) {
	a, b := pipe(t)
	var body dbus.Encoder
	body.String("x")
	body.Bool(true)
	want := dbus.Message{Type: dbus.TypeSignal, Serial: 9, ReplyTo: 3, Path: "/p", Interface: "i.f", Member: "M", Dest: ":1.3", Sender: ":1.4", Sig: "sb", Body: body.B}
	if _, err := a.Write(want.Marshal()); err != nil {
		t.Fatal(err)
	}
	got, err := dbus.ReadMessage(b)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
	d := dbus.Decoder{B: got.Body}
	if s, v := d.String(), d.Bool(); s != "x" || !v || d.Failed() {
		t.Fatal(s, v, d.Failed())
	}
}

// TestRefusesBadMessages: sizes are checked before buffers are made, and a
// header whose strings run past its end is refused.
func TestRefusesBadMessages(t *testing.T) {
	good := dbus.Message{Type: dbus.TypeSignal, Serial: 1, Path: "/p", Interface: "i.f", Member: "M"}.Marshal()
	for name, edit := range map[string]func([]byte){
		"big body":    func(b []byte) { binary.LittleEndian.PutUint32(b[4:], 1<<31) },
		"big header":  func(b []byte) { binary.LittleEndian.PutUint32(b[12:], 1<<31) },
		"big endian":  func(b []byte) { b[0] = 'B' },
		"long string": func(b []byte) { binary.LittleEndian.PutUint32(b[20:], 1<<30) },
		"bad type":    func(b []byte) { b[18] = 'q' },
	} {
		t.Run(name, func(t *testing.T) {
			a, b := pipe(t)
			raw := append([]byte(nil), good...)
			edit(raw)
			if _, err := a.Write(raw); err != nil {
				t.Fatal(err)
			}
			_ = b.SetDeadline(time.Now().Add(time.Second))
			if m, err := dbus.ReadMessage(b); err == nil {
				t.Fatalf("accepted %+v", m)
			}
		})
	}
}

// TestSignalDuringCall: a signal that arrives while a call waits for its
// reply is kept, not dropped.
func TestSignalDuringCall(t *testing.T) {
	bus := dbustest.Start(t)
	c, err := dbus.DialSystem(5 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.AddMatch("type='signal',member='PrepareForSleep'"); err != nil {
		t.Fatal(err)
	}
	bus.PrepareForSleep(true)
	if _, err := c.Call("org.freedesktop.login1", "/org/freedesktop/login1", "org.freedesktop.login1.Manager", "GetSession", "auto"); err != nil {
		t.Fatal(err)
	}
	m, err := c.NextSignal()
	d := dbus.Decoder{B: m.Body}
	if err != nil || m.Member != "PrepareForSleep" || !d.Bool() {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := c.Call("a.b", "/", "a.b", "Nope"); err == nil {
		t.Fatal("an error reply was not reported")
	}
}
