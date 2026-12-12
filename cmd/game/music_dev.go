//go:build dev

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/contracts/assets"
	a "github.com/trogonengine/trogon/contracts/audio"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/assets/bake"
	"github.com/trogonengine/trogon/plugins/audio"
)

// Preview an owner-supplied track without creating .meta files, scanning
// its directory, changing the project, or including the track in releases.
func (d *development) startMusic(group *core.TaskGroup) error {
	if d == nil || d.musicPath == "" {
		return nil
	}
	src, err := os.Open(d.musicPath)
	if err != nil {
		return err
	}
	handedOff := false
	defer func() {
		if !handedOff {
			_ = src.Close()
		}
	}()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() > 128<<20 {
		return errors.New("expected a regular Ogg Vorbis file up to 128 MiB")
	}
	start, end, err := musicLoop(d.musicPath)
	if err != nil {
		return err
	}
	f, read, err := audio.NewVorbisDecoder(group.Context(), io.NewSectionReader(src, 0, st.Size()), start, end)
	if err != nil {
		return fmt.Errorf("music: %w", err)
	}
	stream, err := audio.NewStream(f)
	if err != nil {
		return err
	}
	if err := group.Go("music", func(ctx context.Context) error {
		defer src.Close()
		return stream.Run(ctx, read)
	}); err != nil {
		return err
	}
	handedOff = true
	d.pendingMusic = &a.Clip{Stream: stream}
	d.musicReady = stream.Ready()
	if tr := d.bench.traversal; tr != nil {
		tr.music, tr.musicRate = stream, f.Rate
	}
	return nil
}

func musicLoop(path string) (int, int, error) {
	file, err := os.Open(path + bake.MetaExt)
	if errors.Is(err, os.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	defer file.Close()
	const limit = 1 << 20
	info, err := file.Stat()
	if err != nil {
		return 0, 0, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return 0, 0, errors.New("invalid music sidecar")
	}
	b, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return 0, 0, err
	}
	if len(b) > limit {
		return 0, 0, errors.New("music sidecar exceeds 1 MiB")
	}
	meta, err := bake.ParseMeta(b)
	if err != nil {
		return 0, 0, err
	}
	if meta.Importer != "" && meta.Importer != "ogg" {
		return 0, 0, fmt.Errorf("unexpected music importer %q", meta.Importer)
	}
	in := bake.NewImportContext(filepath.Base(path), meta.GUID, nil, meta.Settings, assets.DefaultLimits(), nil)
	return bake.OggLoopPoints(in)
}

// The tick is the mixer queue's only producer. Retry a full queue without
// racing the worker or blocking on a decoder in FixedUpdate.
func (d *development) playMusic(m *audio.Mixer) {
	if d == nil || d.pendingMusic == nil {
		return
	}
	select {
	case <-d.musicReady:
		if m.Submit(a.Command{Kind: a.Play, ID: 9, Sound: a.Sound{Clip: d.pendingMusic, Bus: a.Music, Gain: 1, Priority: 1}}) {
			d.pendingMusic = nil
			d.musicReady = nil
		}
	default:
	}
}
