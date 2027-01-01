package main

import (
	"context"
	"fmt"
	"image"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/material"
)

type sphereRequest struct {
	values assets.Material
	cache  *browser.MaterialSphere
	image  *image.RGBA
	failed bool
	ready  bool
	cancel context.CancelFunc
}

type sphereResult struct {
	request  *sphereRequest
	image    *image.RGBA
	textures []string
	err      error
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
	m.cancelReload()
	prev.stop()
	next := &sphereRequest{values: values}
	if prev != nil {
		next.cache = prev.cache
		next.image = prev.image
	} else {
		next.cache = new(browser.MaterialSphere)
	}
	m.sphere = next
}

func (r *sphereRequest) stop() {
	if r != nil && r.cancel != nil {
		r.cancel()
	}
}

func (m *materialEdit) cancelReload() {
	m.reload.stop()
	m.reload = nil
}

// Never attach a writer to the worker's read-only source snapshot. Clean
// documents run through the browser's material importer. For unsaved edits
// resample the maps bound in the captured values instead of the saved ones.
func (result *sphereResult) reload(ctx context.Context, project string, root *os.Root, id assets.GUID, path string, dirty bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d, err := material.Open(project, id)
	if err != nil {
		return err
	}
	if d.Path() != path || (!dirty && !reflect.DeepEqual(d.Values(), result.request.values)) {
		return fmt.Errorf("material changed on disk, reopen %s", path)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	result.textures, err = d.Textures()
	if err != nil {
		return err
	}
	if dirty {
		result.image, err = result.request.cache.Render(ctx, root, result.request.values)
	} else {
		item := browser.Item{Path: strings.TrimPrefix(path, "assets/"), ID: id, Importer: "material"}
		result.image, err = browser.Thumbnail(ctx, root, item)
	}
	return err
}

func (e *editor) publishSphere(result sphereResult) {
	m, req := e.mat, result.request
	if m == nil || (req != m.reload && req != m.sphere) {
		return
	}
	req.ready = true
	req.failed = result.err != nil || result.image == nil
	e.layer = nil
	if req == m.reload {
		if req.failed {
			e.status = fmt.Sprintf("Ctrl+R to retry    /    Reload failed: %v", result.err)
			return
		}
		// Keep the current selection even if new imports changed its index
		// while the worker was running.
		index := 0
		if len(m.textures) != 0 {
			index = max(0, slices.Index(result.textures, m.textures[m.index]))
		}
		m.textures, m.index = result.textures, index
		m.sphere, m.reload = req, nil
		e.status = "Reloaded " + m.doc.Path()
	}
	req.image = result.image
}

// The worker never accesses the live document or overlay. Only one render
// may touch a map cache at a time, including during an undo or close.
func (e *editor) pollSphere() {
	b := &e.browser
	if b.sphere != nil {
		select {
		case result := <-b.sphere:
			b.sphere = nil
			e.publishSphere(result)
		default:
			return
		}
	}
	m := e.mat
	if m == nil {
		return
	}
	req := m.sphere
	// A failed reload must not suppress a queued first preview.
	reload := m.reload != nil && !m.reload.ready
	if reload {
		req = m.reload
	}
	if req == nil || req.ready {
		return
	}
	project, id, path, dirty := e.root, m.id, m.doc.Path(), m.doc.Dirty()
	done := make(chan sphereResult, 1)
	b.sphere = done
	jobs := b.workers()
	ctx, cancel := context.WithCancel(jobs.Context())
	req.cancel = cancel
	err := jobs.Go("material sphere", func(context.Context) error {
		defer cancel()
		result := sphereResult{request: req}
		defer func() {
			if v := recover(); v != nil {
				result.err = fmt.Errorf("material preview failed: %v", v)
				result.image = nil
			}
			done <- result
		}()
		root, err := assetRoot(project)
		if err != nil {
			result.err = err
			return nil
		}
		defer root.Close()
		if reload {
			result.err = result.reload(ctx, project, root, id, path, dirty)
		} else {
			result.image, result.err = req.cache.Render(ctx, root, req.values)
		}
		return nil
	})
	if err != nil {
		cancel()
		done <- sphereResult{request: req, err: err}
	}
}
