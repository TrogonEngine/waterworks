//go:build !dev

package main

import "github.com/trogonengine/trogon/core"

func (*development) open() error                   { return nil }
func (*development) page(*core.App, *client) error { return nil }
