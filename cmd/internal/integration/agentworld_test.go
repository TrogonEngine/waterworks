//go:build agentapi

package integration_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	worldplugin "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

const token = "token-integration-0000"

type prefabTypes struct{ core.BasePlugin }

func (prefabTypes) ID() string                  { return "test.prefabtypes" }
func (prefabTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (prefabTypes) Build(a *core.App) error {
	return world.Register(a, world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance()))
}

func startWithAssets(t *testing.T, root string, limits agent.Limits) (*core.App, *agentapi.Plugin) {
	t.Helper()
	// Bottles get the store's bottle box, other entities their mesh's.
	mesh, err := agentapi.MeshBounds(testscene.WaterworksAssets())
	if err != nil {
		t.Fatal(err)
	}
	local := func(s world.Store, e world.Entity) ([3]float32, [3]float32, bool) {
		if lo, hi, ok := roomview.LocalBounds(s, e); ok {
			return lo, hi, true
		}
		return mesh(s, e)
	}
	api := agentapi.NewPlugin(agentapi.Config{AssetRoot: root, Limits: limits, StepOnly: true, LocalBounds: local, Tokens: []agentapi.Token{
		{AgentID: "a", Token: token, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeEditAll}}}})
	app := core.NewApp(worldplugin.New(), prefabTypes{}, api)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	group := core.NewTaskGroup(context.Background(), "test.driver", nil)
	if err := group.Go("drive", func(ctx context.Context) error {
		return api.Driver(time.Millisecond).Drive(ctx, app)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := group.Shutdown(10 * time.Second); err != nil {
			t.Errorf("driver: %v", err)
		}
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return app, api
}

// inStore runs fn with the store of the named world, on the App goroutine.
func inStore(t *testing.T, app *core.App, name string, fn func(world.Store)) {
	t.Helper()
	err := app.Do(context.Background(), func() error {
		w, ok := app.World(name)
		if !ok {
			return fmt.Errorf("no world %q", name)
		}
		s, ok := world.StoreOf(w)
		if !ok {
			return fmt.Errorf("world %q has no store", name)
		}
		fn(s)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// client is a JSON-RPC client on one end of a pipe.
type client struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
	id   int
}

func connect(t *testing.T, api *agentapi.Plugin) *client {
	t.Helper()
	srv, cli := net.Pipe()
	if err := api.ServeConn(srv); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	return &client{t: t, conn: cli, r: bufio.NewReaderSize(cli, 1<<20)}
}

func (c *client) call(method string, params any) agent.Response {
	c.t.Helper()
	c.id++
	req := agent.Request{JSONRPC: "2.0", ID: json.RawMessage(strconv.Itoa(c.id)), Method: method, Params: raw(params)}
	b, _ := json.Marshal(req)
	_ = c.conn.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := c.conn.Write(append(b, '\n')); err != nil {
		c.t.Fatalf("write: %v", err)
	}
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		c.t.Fatalf("read: %v", err)
	}
	var resp agent.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		c.t.Fatalf("bad response %q: %v", line, err)
	}
	return resp
}

func (c *client) ok(method string, params, out any) {
	c.t.Helper()
	resp := c.call(method, params)
	if resp.Error != nil {
		c.t.Fatalf("%s: %v (details %v)", method, resp.Error, resp.Error.Data.Details)
	}
	if out != nil {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			c.t.Fatalf("%s: decoding %s: %v", method, resp.Result, err)
		}
	}
}

func (c *client) fail(method string, params any, code core.ErrorCode) {
	c.t.Helper()
	resp := c.call(method, params)
	if resp.Error == nil {
		c.t.Fatalf("%s: succeeded (%s), want %s", method, resp.Result, code)
	}
	if resp.Error.Data == nil || resp.Error.Data.Code != code {
		c.t.Fatalf("%s: error %v, want code %s", method, resp.Error, code)
	}
}
