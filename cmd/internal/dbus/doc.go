// Package dbus is a minimal D-Bus client for the few calls and signals the
// game uses on the Linux system bus (logind's delay lock, sleep and lock
// signals). It speaks the wire protocol directly, so the release binary
// links no D-Bus library. The package is empty on other systems.
package dbus
