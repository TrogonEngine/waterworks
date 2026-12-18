package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/waterworks/cmd/internal/playtest"
	"github.com/trogonengine/waterworks/game/rooms"
)

func compareRoute(ctx context.Context, root, name, file string, out io.Writer) error {
	names, err := playtest.Files(root)
	if err != nil {
		return err
	}
	if !slices.Contains(names, name) {
		return errors.New("unknown baseline scenario")
	}
	read := func(path string) ([]byte, error) {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return nil, errors.New("expected a regular scenario file of at most 1 MiB")
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, (1<<20)+1))
	}
	original, err := read(filepath.Join(root, "testdata", "scenarios", "refgame", name+".json"))
	if err != nil {
		return err
	}
	variant, err := read(file)
	if err != nil {
		return err
	}
	level, err := rooms.Sources()
	if err != nil {
		return err
	}
	report, err := playtest.CompareRoutes(ctx, level, name, original, variant)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
