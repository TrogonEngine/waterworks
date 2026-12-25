package main

import (
	"fmt"

	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// startupLoad tracks only this client's mesh requests and built-in pipeline
// variants. Other scopes can load independently without blocking the menu.
type startupLoad struct {
	meshes    []assets.GUID
	scope     assets.ScopeID
	handles   []assets.Handle
	registry  assets.Registry
	keys      []gfx.PipelineKey
	pipelines gfx.PipelineCache
	progress  float32
}

func (l *startupLoad) add(data []byte) error {
	kind, _, guid, err := assets.PeekHeader(data)
	if err != nil {
		return err
	}
	if kind != assets.KindMesh {
		return fmt.Errorf("startup: expected mesh, got %s", kind)
	}
	l.meshes = append(l.meshes, guid)
	return nil
}

// Submit the first requests in Update. The registry publishes worker
// results in PreUpdate, so the first loading panel reflects pending work.
func (l *startupLoad) poll() (bool, error) {
	if l.scope == 0 {
		scope, err := l.registry.NewScope("waterworks.startup")
		if err != nil {
			return false, err
		}
		l.scope = scope
		for _, id := range l.meshes {
			h, err := l.registry.Request(scope, id, assets.KindMesh)
			if err != nil {
				return false, err
			}
			l.handles = append(l.handles, h)
		}
	}
	ready := 0
	for _, h := range l.handles {
		status := l.registry.Status(h)
		switch status.State {
		case assets.StateReady:
			ready++
		case assets.StatePending:
		default:
			return false, fmt.Errorf("startup mesh %s: %s: %v", status.GUID, status.State, status.Err)
		}
	}
	if len(l.keys) > 0 {
		// Check settled before looking up keys. A build can finish between
		// lookups, in which case the next poll will report its result.
		settled := l.pipelines.Settled()
		for _, k := range l.keys {
			if _, ok := l.pipelines.Lookup(k); ok {
				ready++
			} else if settled {
				return false, fmt.Errorf("startup: failed to build %s", k.Shader)
			}
		}
	}
	total := len(l.handles) + len(l.keys)
	if total == 0 {
		return false, fmt.Errorf("startup: no assets requested")
	}
	l.progress = float32(ready) / float32(total)
	return ready == total, nil
}

func (l *startupLoad) close() error {
	if l.scope == 0 {
		return nil
	}
	err := l.registry.ReleaseScope(l.scope)
	l.scope = 0
	return err
}
