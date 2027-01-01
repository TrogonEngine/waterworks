//go:build agentapi

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
)

// Compare the published panel to the actual paged RPC after the batch.
// All UI copying has finished before starting the independent RPC driver.
func TestPanelMatchesWorldTree(t *testing.T) {
	token := agentapi.Token{AgentID: "panel-test", Token: "local-panel-test", Scopes: []agent.Scope{agent.ScopeRead}}
	api := agentapi.NewPlugin(agentapi.Config{Tokens: []agentapi.Token{token}, ReadOnly: true})
	e := playEditorPlugins(t, api)
	checkPanelBatch(t, e, func(w *core.World, seen map[uuid.UUID]bool) {
		name := w.Name()
		server, client := net.Pipe()
		defer client.Close()
		if err := api.ServeConn(server); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		done := make(chan error, 1)
		app := w.App()
		go func() { done <- api.Driver(time.Millisecond).Drive(ctx, app) }()
		defer func() {
			cancel()
			if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		}()
		if err := client.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
			t.Fatal(err)
		}
		enc, dec := json.NewEncoder(client), json.NewDecoder(client)
		call := func(method string, params any, out any) {
			t.Helper()
			raw, err := json.Marshal(params)
			if err != nil {
				t.Fatal(err)
			}
			if err := enc.Encode(agent.Request{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: method, Params: raw}); err != nil {
				t.Fatal(err)
			}
			var result agent.Response
			if err := dec.Decode(&result); err != nil {
				t.Fatal(err)
			}
			if result.Error != nil {
				t.Fatal(result.Error)
			}
			if out != nil {
				if err := json.Unmarshal(result.Result, out); err != nil {
					t.Fatal(err)
				}
			}
		}
		call(agent.MethodSessionOpen, agent.OpenParams{AgentID: token.AgentID, Token: token.Token, APIVersion: agent.APIVersion}, nil)
		prm := agent.TreeParams{World: name}
		count := 0
		for pages := 1; pages <= 100; pages++ {
			var page agent.TreeResult
			call(agent.MethodWorldTree, prm, &page)
			for _, row := range page.Entities {
				if !seen[row.ID] {
					t.Fatal("missing panel row or duplicate RPC result", row.ID)
				}
				delete(seen, row.ID)
				count++
			}
			if page.NextCursor == "" {
				if len(seen) != 0 || count != page.Total {
					t.Fatal("mismatched totals", len(seen), count, page.Total)
				}
				t.Logf("%d entities in %d pages", count, pages)
				return
			}
			prm.Cursor = page.NextCursor
		}
		t.Fatal("pagination did not converge")
	})
}
