package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	game "github.com/trogonengine/waterworks/cmd/internal/buildinfo"
	"github.com/trogonengine/waterworks/game/settings"
)

const (
	module     = "github.com/trogonengine/waterworks"
	binaryName = "waterworks"
	goos       = "linux"
	goarch     = "amd64"

	// The release runs on every amd64 processor. v3 is no faster: the whole
	// playthrough simulates at 92 to 95 times real time, v1 at 94 to 98
	// (Core i7-12700). It also fuses multiply-adds, so its state hashes
	// differ, and a save or a replay of one level fails on the other. A
	// release above v1 would need a processor check with a native message
	// before the first instruction of that level.
	goamd64 = "v1"
)

//go:embed icon.svg
var icon []byte

// desktopEntry names the window's class so that shells match the window
// with the entry on X11. On Wayland they use the file's name.
const desktopEntry = `[Desktop Entry]
Type=Application
Version=1.5
Name=The Waterworks
GenericName=Puzzle Game
GenericName[pt_BR]=Jogo de quebra-cabeça
Comment=Follow the pipes and bring the pumps back
Comment[pt_BR]=Siga os canos e religue as bombas
Exec=` + binaryName + `
Icon=` + settings.AppID + `
StartupWMClass=` + settings.AppID + `
Terminal=false
Categories=Game;LogicGame;
Keywords=puzzle;3d;water;pumps;
Keywords[pt_BR]=quebra-cabeça;3d;água;bombas;
`

// archive is a finished release.
type archive struct {
	path string
	dir  string // the one directory inside
	sum  [sha256.Size]byte
}

// file is one file of the archive.
type file struct {
	name string
	mode int64
	data []byte
}

// build compiles the game from the checkout at root and writes its archive
// into the directory out.
func build(ctx context.Context, root, out string, allowModified bool) (archive, error) {
	tmp, err := os.MkdirTemp("", "waterworks-release-")
	if err != nil {
		return archive{}, err
	}
	defer os.RemoveAll(tmp)
	bin := filepath.Join(tmp, binaryName)
	toolchain, err := pinnedToolchain(root)
	if err != nil {
		return archive{}, err
	}
	info, err := compile(ctx, root, bin, toolchain)
	if err != nil {
		return archive{}, err
	}
	if err := checkBuild(info, toolchain, allowModified); err != nil {
		return archive{}, err
	}
	commit, err := time.Parse(time.RFC3339, setting(info, "vcs.time"))
	if err != nil {
		return archive{}, fmt.Errorf("commit time: %w", err)
	}
	data, err := os.ReadFile(bin)
	if err != nil {
		return archive{}, err
	}
	a := archive{dir: fmt.Sprintf("%s-%s-%s-%s", binaryName, game.Describe(info).Label(), goos, goarch)}
	var buf bytes.Buffer
	if err := pack(&buf, a.dir, commit, []file{
		{binaryName, 0o755, data},
		{settings.AppID + ".desktop", 0o644, []byte(desktopEntry)},
		{settings.AppID + ".svg", 0o644, icon},
	}); err != nil {
		return archive{}, err
	}
	a.sum = sha256.Sum256(buf.Bytes())
	a.path = filepath.Join(out, a.dir+".tar.gz")
	return a, write(a.path, buf.Bytes())
}

// compile builds the game and returns the build info in the binary.
func compile(ctx context.Context, root, bin, toolchain string, flags ...string) (*debug.BuildInfo, error) {
	args := append([]string{"build", "-trimpath", "-buildvcs=true", "-o", bin}, flags...)
	cmd := exec.CommandContext(ctx, "go", append(args, "./cmd/game")...)
	cmd.Dir = root
	// GOFLAGS is set whole, so nothing of the caller's environment or of
	// go env -w reaches the build. checkBuild covers the rest.
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch, "GOAMD64="+goamd64,
		"GOWORK=off", "GOFLAGS=-mod=readonly", "GOEXPERIMENT=", "GOTOOLCHAIN="+toolchain)
	if b, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("go build: %w\n%s", err, b)
	}
	return buildinfo.ReadFile(bin)
}

// pinnedToolchain pairs the go.mod bootstrap version with the exact
// Trogon release compiler built by CI. Asking the Go driver for the
// bootstrap version here would switch away from runtime/native.
func pinnedToolchain(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "toolchain" {
			if f[1] != "go1.27.1" {
				return "", fmt.Errorf("no pinned Trogon Go compiler for bootstrap %s", f[1])
			}
			return "go1.27.5-trogon13", nil
		}
	}
	return "", errors.New("go.mod pins no toolchain")
}

func setting(info *debug.BuildInfo, key string) string {
	for _, s := range info.Settings {
		if s.Key == key {
			return s.Value
		}
	}
	return ""
}

// checkBuild refuses a binary that was not built as a release. It accepts
// only the settings it knows, so a build tag, a linker flag or an
// experiment that the environment slipped in fails.
func checkBuild(info *debug.BuildInfo, toolchain string, allowModified bool) error {
	var errs []error
	if info.Path != module+"/cmd/game" {
		errs = append(errs, fmt.Errorf("built %s", info.Path))
	}
	if info.GoVersion != toolchain {
		errs = append(errs, fmt.Errorf("built with %s, release requires %s", info.GoVersion, toolchain))
	}
	want := map[string]string{
		"-buildmode": "exe", "-compiler": "gc", "-pgo": "default.pgo", "-trimpath": "true", "CGO_ENABLED": "0",
		"GOOS": goos, "GOARCH": goarch, "GOAMD64": goamd64, "vcs": "git",
	}
	for _, s := range info.Settings {
		v, known := want[s.Key]
		switch {
		case known:
			if s.Value != v {
				errs = append(errs, fmt.Errorf("%s is %q, want %q", s.Key, s.Value, v))
			}
			delete(want, s.Key)
		case s.Key == "vcs.modified":
			if s.Value != "false" && !allowModified {
				errs = append(errs, errors.New("the checkout has uncommitted changes"))
			}
		case s.Key == "vcs.revision" || s.Key == "vcs.time":
		default:
			errs = append(errs, fmt.Errorf("unexpected build setting %s=%s", s.Key, s.Value))
		}
	}
	for k, v := range want {
		errs = append(errs, fmt.Errorf("no build setting %s=%s", k, v))
	}
	for _, k := range []string{"vcs.revision", "vcs.time"} {
		if setting(info, k) == "" {
			errs = append(errs, fmt.Errorf("no %s: build from a git checkout", k))
		}
	}
	for path, version := range game.Describe(info).Modules {
		if version == "local" {
			errs = append(errs, fmt.Errorf("module %s comes from a local directory", path))
		}
	}
	return errors.Join(errs...)
}

// pack writes files as a .tar.gz with everything that varies fixed: the
// commit's time, root as the owner and the order given.
func pack(w io.Writer, dir string, at time.Time, files []file) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)
	header := func(name string, kind byte, mode, size int64) error {
		return tw.WriteHeader(&tar.Header{
			Format: tar.FormatUSTAR, Typeflag: kind, Name: name, Mode: mode, Size: size, ModTime: at.UTC(),
		})
	}
	if err := header(dir+"/", tar.TypeDir, 0o755, 0); err != nil {
		return err
	}
	for _, f := range files {
		if err := header(dir+"/"+f.name, tar.TypeReg, f.mode, int64(len(f.data))); err != nil {
			return err
		}
		if _, err := tw.Write(f.data); err != nil {
			return err
		}
	}
	return errors.Join(tw.Close(), gz.Close())
}

// write puts b at path through a temporary file, so an interrupted run
// leaves no half archive under the final name.
func write(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp.*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, werr := f.Write(b)
	if err := errors.Join(werr, f.Chmod(0o644), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
