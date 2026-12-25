// Package pakbake bakes the Waterworks asset tree into the game's .pak.
package pakbake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/trogonengine/trogon/assets/bake"
	"github.com/trogonengine/trogon/assets/pak"
)

// Write bakes every source under root (the repository's assets/) with a
// fresh cache in a temporary directory and writes the pak to w. It fails
// on any problem or warning: the pak ships, so nothing in it may be
// half-right.
func Write(ctx context.Context, root string, w io.Writer) error {
	cache, err := os.MkdirTemp("", "waterworks-pakbake-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(cache)
	var warnings bytes.Buffer
	b, err := bake.Open(bake.Config{Root: root, CacheDir: cache, Log: slog.New(slog.NewTextHandler(&warnings, nil))})
	if err != nil {
		return err
	}
	defer b.Close()
	if p := b.Problems(); len(p) > 0 {
		return fmt.Errorf("asset tree problems: %v", p)
	}
	objects, err := b.Objects(ctx)
	if err != nil {
		return err
	}
	if warnings.Len() > 0 {
		return errors.New("bake warnings:\n" + warnings.String())
	}
	entries := make([]pak.Entry, len(objects))
	for i, o := range objects {
		entries[i] = pak.Entry{GUID: o.GUID, Data: o.Data}
	}
	return pak.Write(w, entries)
}
