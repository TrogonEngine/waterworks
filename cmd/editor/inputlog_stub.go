//go:build !dev

package main

import "github.com/trogonengine/trogon/core"

// startInputLog does nothing outside dev builds (inputlog_dev.go).
func (e *editor) startInputLog(*core.App) error { return nil }
