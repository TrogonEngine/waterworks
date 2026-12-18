//go:build !agentapi || nullbackend

package main

import "github.com/trogonengine/trogon/headless"

// drawScreens does nothing: only an agent host draws screens, and the UI
// library would link system libraries into the null build.
func drawScreens(*headless.Options) {}
