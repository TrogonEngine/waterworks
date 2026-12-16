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
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/agents/agentapi"
	"github.com/trogonengine/core"
	collision "github.com/trogonengine/physics"
	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
	"github.com/trogonengine/waterworks/game/rooms"
)

// agentPhysics: an agent build composes the physics plugin, which
// registers the collider component the editor registers otherwise.
const agentPhysics = true

// agentHostFlags are the editor's agent API flags.
type agentHostFlags struct {
	socket, tokens, audit *string
	readOnly              *bool
}

var agentFlags *agentHostFlags

// addAgentFlags registers the agent API flags on fs.
func addAgentFlags(fs *flag.FlagSet) {
	agentFlags = &agentHostFlags{
		socket:   fs.String("agent-socket", "", "serve the agent API on this Unix socket (0600) while the editor runs"),
		tokens:   fs.String("token-file", "", "with -agent-socket: the agent token file (0600), {\"tokens\": [{\"agent_id\", \"token\", \"scopes\"}]}"),
		audit:    fs.String("agent-audit", "", "with -agent-socket: append the audit log (one JSON line per call) to this file instead of <project>/.engine/audit/"),
		readOnly: fs.Bool("agent-read-only", false, "with -agent-socket: start with every agent call that changes a world refused"),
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
		LocalBounds: local, PrefabRoot: cfg.PrefabRoot, HumanSelection: cfg.HumanSelection, Scenarios: projectScenarios(cfg.Root),
	}), nil
}

// projectScenarios serves test.run and test.save over the project's
// scenario corpus, or nil when it has none.
func projectScenarios(root string) *agentapi.Scenarios {
	h := playtest.NewHost(root, rooms.Sources)
	if info, err := os.Stat(h.Dir); err != nil || !info.IsDir() {
		return nil
	}
	return &agentapi.Scenarios{Dir: h.Dir, Run: h.Run}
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
		Audit: audit, ReadOnly: *agentFlags.readOnly, Root: e.root, Logger: log, PrefabRoot: e.prefabRoot, HumanSelection: e.humanSelection})
	if err != nil {
		return nil, err
	}
	e.agents.feed = feedOf(api)
	return []core.Plugin{collision.New(), api}, nil
}
