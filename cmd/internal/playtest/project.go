package playtest

import (
	"context"
	"os"
	"path/filepath"

	"github.com/trogonengine/waterworks/game/rooms"
)

// Project serves test.run and test.save for a host that edits the
// project's files, such as the editor (M5.4, exit gate of M5): Dir is the
// corpus under the project root, and the level is read from the files on
// disk at every run, so a saved room counts at once. RunFiles runs with
// some files in place of the disk's, such as an agent workspace's room
// scene (agentapi.Scenarios.RunFiles).
type Project struct {
	Dir   string
	level string // the level scene, a path on disk
}

// NewProject serves the corpus under root against the level at the
// project-relative path level.
func NewProject(root, level string) *Project {
	return &Project{Dir: directory(root), level: filepath.Join(root, level)}
}

// Run runs one scenario given as bytes against the project's files.
func (p *Project) Run(ctx context.Context, name string, data []byte, fault bool) (Case, *Fault, error) {
	return p.RunFiles(ctx, name, data, fault, nil)
}

// RunFiles runs one scenario with files, by name in the level's
// directory, in place of the files on disk.
func (p *Project) RunFiles(ctx context.Context, name string, data []byte, fault bool, files map[string][]byte) (Case, *Fault, error) {
	b, err := p.Bundle(files)
	if err != nil {
		return Case{}, nil, err
	}
	return NewSuite(b, Options{CheckFaults: fault}).RunData(ctx, name, data)
}

// Bundle resolves the level with files in place of the disk's.
func (p *Project) Bundle(files map[string][]byte) (*rooms.Bundle, error) {
	dir, err := os.OpenRoot(filepath.Dir(p.level))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	data, ok := files[filepath.Base(p.level)]
	if !ok {
		if data, err = dir.ReadFile(filepath.Base(p.level)); err != nil {
			return nil, err
		}
	}
	return rooms.ResolveEdits(data, dir.FS(), files)
}
