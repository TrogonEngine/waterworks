package main

import (
	"context"
	"image"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/editor/browser"
)

type sphereRequest struct {
	values assets.Material
	cache  *browser.MaterialSphere
	image  *image.RGBA
	failed bool
	ready  bool
}

type sphereResult struct {
	request *sphereRequest
	image   *image.RGBA
}

// Coalesce edits before dispatch. Hex typing and texture browsing do not
// change the material until committed.
func (m *materialEdit) queueSphere(values assets.Material) {
	prev := m.sphere
	if prev != nil {
		old := &prev.values
		if old.BaseColor == values.BaseColor && old.Emissive == values.Emissive && old.Textures == values.Textures &&
			old.Metallic == values.Metallic && old.Roughness == values.Roughness &&
			old.NormalScale == values.NormalScale && old.OcclusionStrength == values.OcclusionStrength &&
			old.AlphaMode == values.AlphaMode && old.AlphaCutoff == values.AlphaCutoff {
			return
		}
	}
	next := &sphereRequest{values: values}
	if prev != nil {
		next.cache = prev.cache
		next.image = prev.image
	} else {
		next.cache = new(browser.MaterialSphere)
	}
	m.sphere = next
}

// The worker never accesses the document or the overlay. Only one render
// may touch the map cache at a time, including during an undo or close.
func (e *editor) pollSphere() {
	b := &e.browser
	if b.sphere != nil {
		select {
		case result := <-b.sphere:
			b.sphere = nil
			if e.mat != nil && e.mat.sphere == result.request {
				req := result.request
				req.image, req.ready, req.failed = result.image, true, result.image == nil
				e.layer = nil
			}
		default:
			return
		}
	}
	if e.mat == nil || e.mat.sphere == nil || e.mat.sphere.ready {
		return
	}
	req := e.mat.sphere
	project := e.root
	done := make(chan sphereResult, 1)
	b.sphere = done
	err := b.workers().Go("material sphere", func(ctx context.Context) error {
		result := sphereResult{request: req}
		defer func() {
			if recover() != nil {
				result.image = nil
			}
			done <- result
		}()
		root, err := assetRoot(project)
		if err != nil {
			return nil
		}
		defer root.Close()
		result.image, _ = req.cache.Render(ctx, root, req.values)
		return nil
	})
	if err != nil {
		done <- sphereResult{request: req}
	}
}
