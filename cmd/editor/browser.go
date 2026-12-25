package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/browser"
)

type assetPage struct {
	kinds   map[uuid.UUID]string
	history browser.History
	items   []browser.Item
	cards   []ui.AssetCard
	status  string
	next    int
}
type assetPanel struct {
	sphere chan sphereResult
	drag   *browser.Item
	page   assetPage
	jobs   *core.TaskGroup
	done   chan assetPage
	open   bool
}

func (b *assetPanel) close() error {
	b.open = false
	if b.jobs == nil {
		return nil
	}
	err := b.jobs.Shutdown(3 * time.Second)
	b.jobs = nil
	b.done = nil
	b.sphere = nil
	return err
}

func (b *assetPanel) workers() *core.TaskGroup {
	if b.jobs == nil {
		b.jobs = core.NewTaskGroup(context.Background(), "editor.assets", nil)
	}
	return b.jobs
}

func (e *editor) showAssets(start int) {
	b := &e.browser
	if b.done != nil {
		return
	}
	b.open = true
	history := b.page.history
	b.page = assetPage{history: history, status: "Loading assets…"}
	e.layer = nil
	done := make(chan assetPage, 1)
	b.done = done
	project := e.root
	count := ui.AssetColumns(e.width)
	err := b.workers().Go("thumbnails", func(ctx context.Context) error {
		page := assetPage{history: history}
		defer func() {
			if v := recover(); v != nil {
				page = assetPage{status: fmt.Sprintf("Asset preview failed: %v", v)}
			}
			done <- page
		}()
		r, err := assetRoot(project)
		if err != nil {
			page.status = err.Error()
			return nil
		}
		defer r.Close()
		all, err := browser.ListContext(ctx, r)
		if err != nil {
			page.status = err.Error()
			return nil
		}
		kinds, err := browser.ReferenceKindsFromList(ctx, r, all)
		if err != nil {
			page.status = err.Error()
			return nil
		}
		updated, err := history.Refresh(ctx, r, all)
		if err != nil {
			page.status = err.Error()
			return nil
		}
		page.kinds = kinds
		page.history = updated
		if len(all) == 0 {
			page.status = "No imported assets"
			return nil
		}
		if start >= len(all) {
			start = 0
		}
		end := min(start+count, len(all))
		page.items = all[start:end]
		page.status = fmt.Sprintf("%d–%d of %d   /   Click Assets to refresh", start+1, end, len(all))
		if len(all) > count {
			page.next = end
		}
		for _, item := range page.items {
			if ctx.Err() != nil {
				return nil
			}
			img, err := browser.ThumbnailFromList(ctx, r, item, all)
			card := ui.AssetCard{Name: filepath.Base(item.Path), Kind: item.Importer, Image: img}
			if err != nil {
				card.Kind = "No preview"
			}
			page.cards = append(page.cards, card)
		}
		return nil
	})
	if err != nil {
		b.done = nil
		b.page.status = err.Error()
	}
}

func (e *editor) pollAssets() {
	e.pollSphere()
	select {
	case page := <-e.browser.done:
		if page.kinds != nil && e.view != nil {
			e.view.App().MustResource[*world.Types]().SetAssetKinds(page.kinds)
			page.kinds = nil
		}
		e.browser.page = page
		e.browser.done = nil
		e.layer = nil
	default:
	}
}

func (e *editor) assetClick(x, y int) {
	b := &e.browser
	if y < 36 || x < 0 {
		return
	}
	if x >= ui.AssetColumns(e.width)*ui.AssetCardWidth {
		if b.page.next > 0 {
			e.showAssets(b.page.next)
		}
		return
	}
	i := x / ui.AssetCardWidth
	if i >= len(b.page.items) {
		return
	}
	item := b.page.items[i]
	b.page.status = item.Path + "   /   " + item.ID.String()
	if item.Importer == "gltf" && (e.play == nil || e.play.ejected && e.play.failure == nil) && e.meshes != nil {
		b.drag = &item
	}
	if item.Importer == "material" {
		if err := e.editMaterial(item.ID); err != nil {
			b.page.status = err.Error()
		} else {
			b.open = false
		}
	}
}

// assetCommand performs a single explicit file operation without launching
// a window. All destinations are relative to the project's asset root.
func assetCommand(ctx context.Context, project, src, from, to string) (browser.Item, error) {
	if (src == "") == (from == "") || to == "" {
		return browser.Item{}, fmt.Errorf("choose -import-asset or -move-asset and supply -asset-to")
	}
	root, err := assetRoot(project)
	if err != nil {
		return browser.Item{}, err
	}
	defer root.Close()
	if src != "" {
		if !strings.EqualFold(filepath.Ext(src), filepath.Ext(to)) {
			return browser.Item{}, fmt.Errorf("keep the source extension")
		}
		f, err := os.Open(src)
		if err != nil {
			return browser.Item{}, err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return browser.Item{}, err
		}
		maxSize := assets.DefaultLimits().MaxFileBytes
		if !info.Mode().IsRegular() || info.Size() > maxSize {
			return browser.Item{}, fmt.Errorf("expected a regular asset under %d bytes", maxSize)
		}
		data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
		if err != nil {
			return browser.Item{}, err
		}
		return browser.Import(ctx, root, to, data)
	}
	entries, err := browser.List(root)
	if err != nil {
		return browser.Item{}, err
	}
	for _, item := range entries {
		if item.Path == from {
			if err := ctx.Err(); err != nil {
				return browser.Item{}, err
			}
			return browser.Move(root, item, to)
		}
	}
	return browser.Item{}, fmt.Errorf("no indexed asset %q", from)
}

// Resolve source and subasset types before reading a scene or replaying
// its journal. Standalone scene copies need not have an assets directory.
func (e *editor) indexAssetKinds(types *world.Types) error {
	r, err := assetRoot(e.root)
	if errors.Is(err, os.ErrNotExist) {
		types.SetAssetKinds(nil)
		return nil
	}
	if err != nil {
		return err
	}
	defer r.Close()
	kinds, err := browser.ReferenceKinds(r)
	if err != nil {
		return fmt.Errorf("asset references: %w", err)
	}
	types.SetAssetKinds(kinds)
	return nil
}

func assetRoot(project string) (*os.Root, error) {
	r, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return r.OpenRoot("assets")
}

func (e *editor) recoverSidecar() {
	root, err := assetRoot(e.root)
	if err == nil {
		defer root.Close()
		var item browser.Item
		item, err = e.browser.page.history.Recover(context.Background(), root)
		if err == nil {
			e.status = "Recovered " + item.Path
			if e.meshes != nil {
				e.meshes.forget()
			}
			e.showAssets(0)
			return
		}
	}
	e.browser.page.status = err.Error()
	e.status = err.Error()
	e.layer = nil
}
