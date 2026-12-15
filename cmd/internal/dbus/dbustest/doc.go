// Package dbustest is a fake system bus with a logind on it, for tests. It
// never reaches the machine's own bus, so a test can send sleep and lock
// signals without putting the machine to sleep or locking it.
package dbustest
