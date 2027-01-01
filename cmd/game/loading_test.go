package main

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	registry "github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

type startupSource struct {
	registry.Source
	slow   assets.GUID
	resume chan struct{}
}

func (s *startupSource) Open(ctx context.Context, id assets.GUID) ([]byte, error) {
	if id == s.slow {
		select {
		case <-s.resume:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.Source.Open(ctx, id)
}

type startupCache struct {
	gfx.PipelineCache
	ready, settled bool
}

func (c *startupCache) Settled() bool                                 { return c.settled }
func (c *startupCache) Lookup(gfx.PipelineKey) (gfx.PipelineID, bool) { return 1, c.ready }

func TestStartupLoad(t *testing.T) {
	for _, name := range []string{"ready", "missing-mesh", "failed-pipeline", "close-pending"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mem := registry.NewMemSource()
				cache := &startupCache{}
				load := startupLoad{keys: []gfx.PipelineKey{{Shader: "tone"}}, pipelines: cache}
				for i, data := range testscene.WaterworksAssets() {
					if err := load.add(data); err != nil {
						t.Fatal(err)
					}
					if i > 0 || name != "missing-mesh" {
						if err := mem.Put(data); err != nil {
							t.Fatal(err)
						}
					}
				}
				n := len(load.meshes)
				src := &startupSource{mem, load.meshes[n-1], make(chan struct{})}
				reg, err := registry.NewRegistry(registry.RegistryConfig{Source: src, Loaders: 2, Log: slog.New(slog.DiscardHandler)})
				if err != nil {
					t.Fatal(err)
				}
				group := core.NewTaskGroup(context.Background(), "startup", func(err *core.TaskError) { t.Error(err) })
				defer func() {
					if err := group.Shutdown(time.Second); err != nil {
						t.Error(err)
					}
				}()
				defer reg.Close()
				if err := reg.Start(group); err != nil {
					t.Fatal(err)
				}
				load.registry = reg
				defer func() {
					if err := load.close(); err != nil {
						t.Error(err)
					}
				}()
				check := func(ready bool, loaded int) {
					t.Helper()
					got, err := load.poll()
					if err != nil || got != ready || load.progress != float32(loaded)/float32(n+1) {
						t.Fatalf("ready=%v progress=%v error=%v, want ready=%v loaded=%d", got, load.progress, err, ready, loaded)
					}
				}
				check(false, 0)
				synctest.Wait()
				reg.Apply(0)
				if name == "missing-mesh" {
					if ready, err := load.poll(); ready || err == nil || !strings.Contains(err.Error(), load.meshes[0].String()) {
						t.Fatalf("missing mesh ready=%v err=%v", ready, err)
					}
					return
				}
				check(false, n-1)
				if name == "close-pending" {
					if err := load.close(); err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
					if reg.Status(load.handles[n-1]).State != assets.StateUnloaded {
						t.Fatal("startup still holds pending mesh")
					}
					return
				}
				close(src.resume)
				synctest.Wait()
				reg.Apply(0)
				check(false, n)
				cache.settled = true
				if name == "failed-pipeline" {
					if ready, err := load.poll(); ready || err == nil || !strings.Contains(err.Error(), "tone") {
						t.Fatalf("failed pipeline ready=%v err=%v", ready, err)
					}
					return
				}
				cache.ready = true
				check(true, n+1)
				scene, err := reg.NewScope("scene")
				if err != nil {
					t.Fatal(err)
				}
				defer reg.ReleaseScope(scene)
				h, err := reg.Request(scene, load.meshes[0], assets.KindMesh)
				if err != nil || h != load.handles[0] {
					t.Fatalf("did not reuse mesh: %v", err)
				}
				if err := load.close(); err != nil {
					t.Fatal(err)
				}
				if reg.Status(h).State != assets.StateReady || reg.Status(load.handles[1]).State != assets.StateUnloaded {
					t.Fatal("scope release affected scene or leaked unused mesh")
				}
			})
		})
	}
}
