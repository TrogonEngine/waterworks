//go:build !agentapi

package main

import (
	"flag"
	"log/slog"

	"github.com/trogonengine/trogon/core"
)

// addAgentFlags registers nothing: the agent API is only in builds with
// the agentapi tag (agent_host.go).
func addAgentFlags(*flag.FlagSet) {}

// agentPhysics is false: the editor registers the collider itself.
const agentPhysics = false

func (*editor) agentPlugins(*slog.Logger) ([]core.Plugin, error) { return nil, nil }

func serveAgentFarm(_, _ string) (bool, error) { return false, nil }

func (*editor) openAgentRooms() error { return nil }
