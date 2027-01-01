//go:build agentapi

package main

// The live agent API (blueprint §10: "Runs in cmd/headless from M2 and in
// cmd/editor from M5"; M5.1). Built with -tags agentapi and started with
// -agent-socket and -token-file, the editor serves the same API as
// headless on a Unix socket (0600) while the human works. Agents address
// the open documents as edit:<project-relative path>, hold one writer
// lease per edit world, and work in their own ws:<id> workspaces. A build
// without the tag links none of it (agent_host_stub.go).
//
// Unlike headless, the editor's clock keeps running: editor input runs in
// FixedUpdate. Workspaces are step-only worlds (core.WorldConfig.StepOnly):
// they tick only when sim.step asks, with an input of their own, so a
// workspace run gives the same state hashes here as in headless. For that
// the editor composes the same simulation as the headless host: physics
// steps the API's play worlds. The human's Play runs in a session App of
// its own and is not touched.

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/document"
	collision "github.com/trogonengine/trogon/physics"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

// agentPhysics: an agent build composes the physics plugin, which
// registers the collider component the editor registers otherwise.
const agentPhysics = true

// agentHostFlags are the editor's agent API flags.
type agentHostFlags struct {
	socket, tokens, audit *string
	readOnly              *bool
	farm                  *int // agent_farm.go
	farmWorker            *bool
}

var agentFlags *agentHostFlags

// addAgentFlags registers the agent API flags on fs.
func addAgentFlags(fs *flag.FlagSet) {
	agentFlags = &agentHostFlags{
		socket:   fs.String("agent-socket", "", "serve the agent API on this Unix socket (0600) while the editor runs"),
		tokens:   fs.String("token-file", "", "with -agent-socket: the agent token file (0600), {\"tokens\": [{\"agent_id\", \"token\", \"scopes\"}]}"),
		audit:    fs.String("agent-audit", "", "with -agent-socket: append the audit log (one JSON line per call) to this file instead of <project>/.engine/audit/"),
		readOnly: fs.Bool("agent-read-only", false, "with -agent-socket: start with every agent call that changes a world refused"),
		farm:     fs.Int("agent-farm", 0, "with -agent-socket: most worker processes of the agent API's sim.farm (0: one per two CPUs)"),

		farmWorker: fs.Bool("agent-farm-worker", false, "internal: run as a sim.farm worker process, serving jobs on stdin and stdout"),
	}
}

// agentHostConfig is what the editor's agent API needs from the editor.
type agentHostConfig struct {
	Socket, TokenFile string
	Tokens            []agentapi.Token
	Audit             io.Writer
	ReadOnly          bool
	Root              string
	Logger            *slog.Logger
	PrefabRoot        func(*core.World, uuid.UUID) (uuid.UUID, bool) // agent_prefab.go
	HumanSelection    func(*core.World) []uuid.UUID                  // agent_selection.go
	Scenarios         *agentapi.Scenarios                            // agent_scenarios.go
	Farm              *agentapi.Farm                                 // agent_farm.go
	ReloadScene       func(*document.Document, [32]byte) error       // agent_reload.go
	ReloadAssets      func(context.Context, []string) ([]uuid.UUID, error)
}

// newAgentAPI returns the editor's agent API plugin.
func newAgentAPI(cfg agentHostConfig) (*agentapi.Plugin, error) {
	local, err := agentapi.MeshBounds(testscene.WaterworksAssets())
	if err != nil {
		return nil, err
	}
	return agentapi.NewPlugin(agentapi.Config{
		SocketPath: cfg.Socket, TokenFile: cfg.TokenFile, Tokens: cfg.Tokens,
		ReadOnly: cfg.ReadOnly, AssetRoot: cfg.Root, Audit: cfg.Audit, Logger: cfg.Logger,
		LocalBounds: local, PrefabRoot: cfg.PrefabRoot, HumanSelection: cfg.HumanSelection,
		Scenarios: cfg.Scenarios, Farm: cfg.Farm,
		ReloadScene: cfg.ReloadScene, ReloadAssets: cfg.ReloadAssets,
		Screen: agentScreen(cfg.Root),
	}), nil
}

// agentPlugins returns the agent API plugin when -agent-socket asks for it.
func (e *editor) agentPlugins(log *slog.Logger) ([]core.Plugin, error) {
	if agentFlags == nil || *agentFlags.socket == "" {
		return []core.Plugin{collision.New()}, nil
	}
	if *agentFlags.tokens == "" {
		return nil, errors.New("-agent-socket needs -token-file")
	}
	// Every call is audited: to -agent-audit if given, else to the
	// project's rotating .engine/audit/ log (blueprint §10).
	var audit io.Writer
	if *agentFlags.audit != "" {
		f, err := os.OpenFile(*agentFlags.audit, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
		if err != nil {
			return nil, err
		}
		audit = f // closed when the process exits
	} else {
		l, err := agentapi.OpenAuditLog(filepath.Join(e.root, agentapi.AuditDir))
		if err != nil {
			return nil, err
		}
		audit = l // closed when the process exits
	}
	api, err := newAgentAPI(agentHostConfig{Socket: *agentFlags.socket, TokenFile: *agentFlags.tokens,
		Audit: audit, ReadOnly: *agentFlags.readOnly, Root: e.root, Logger: log, PrefabRoot: e.prefabRoot,
		HumanSelection: e.humanSelection, Scenarios: e.agentScenarios(), Farm: e.agentFarm(), ReloadScene: e.reloadScene,
		ReloadAssets: func(ctx context.Context, paths []string) ([]uuid.UUID, error) {
			return e.reloadAssets(ctx, e.app, paths)
		}})
	if err != nil {
		return nil, err
	}
	e.agents.feed = feedOf(api)
	return []core.Plugin{collision.New(), api}, nil
}
