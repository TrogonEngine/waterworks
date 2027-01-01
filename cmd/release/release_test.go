package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/waterworks/game/content"
	"github.com/trogonengine/waterworks/game/settings"
)

const root = "../.."

// built is the archive of the working tree, shared by the tests, and its
// contents unpacked.
var built = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "waterworks-release-test-")
	if err != nil {
		return "", err
	}
	scratch = dir
	a, err := build(context.Background(), root, dir, true)
	if err != nil {
		return "", err
	}
	return a.path, nil
})

// scratch is built's directory, removed when the tests end.
var scratch string

func TestMain(m *testing.M) {
	code := m.Run()
	if scratch != "" {
		_ = os.RemoveAll(scratch)
	}
	os.Exit(code)
}

// release returns the archive and a fresh copy of its binary. Windows and
// macOS can build it but not run it.
func release(t *testing.T) (archive, binary string) {
	t.Helper()
	archive, err := built()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries(t, archive) {
		if filepath.Base(e.Name) == binaryName {
			binary = filepath.Join(t.TempDir(), binaryName)
			if err := os.WriteFile(binary, e.data, os.FileMode(e.Mode)); err != nil {
				t.Fatal(err)
			}
			return archive, binary
		}
	}
	t.Fatalf("no %s in %s", binaryName, archive)
	return "", ""
}

func needsLinux(t *testing.T) {
	t.Helper()
	if runtime.GOOS != goos || runtime.GOARCH != goarch {
		t.Skipf("runs the %s/%s release", goos, goarch)
	}
}

type entry struct {
	*tar.Header
	data []byte
}

func entries(t *testing.T, archive string) []entry {
	t.Helper()
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if !gz.ModTime.IsZero() || gz.Name != "" {
		t.Errorf("the gzip header varies: %v %q", gz.ModTime, gz.Name)
	}
	var all []entry
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return all
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, entry{h, b})
	}
}

// TestLinuxArchive: the archive holds the game with mode 0755, a desktop
// entry that validates and the icon it names, all owned by root and dated
// by the commit.
func TestLinuxArchive(t *testing.T) {
	archive, binary := release(t)
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	dir := strings.TrimSuffix(filepath.Base(archive), ".tar.gz") + "/"
	want := []struct {
		name string
		mode int64
	}{
		{dir, 0o755}, {dir + binaryName, 0o755}, {dir + settings.AppID + ".desktop", 0o644}, {dir + settings.AppID + ".svg", 0o644},
	}
	all := entries(t, archive)
	if len(all) != len(want) {
		t.Fatalf("%d entries, want %d", len(all), len(want))
	}
	for i, e := range all {
		if e.Name != want[i].name || e.Mode != want[i].mode || e.Uid != 0 || e.Gid != 0 || e.Uname != "" || e.Gname != "" ||
			e.ModTime.UTC().Format(time.RFC3339) != setting(info, "vcs.time") {
			t.Errorf("entry %d: %s mode %o owner %d:%d %s", i, e.Name, e.Mode, e.Uid, e.Gid, e.ModTime)
		}
	}
	f, err := elf.NewFile(bytes.NewReader(all[1].data))
	if err != nil || f.Machine != elf.EM_X86_64 {
		t.Fatalf("not an x86-64 program: %v", err)
	}
	// Recorded for the launch matrix: the window loads the system's
	// libraries, so the program names the glibc loader.
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			b, _ := io.ReadAll(p.Open())
			t.Logf("interpreter %s", bytes.TrimRight(b, "\x00"))
		}
	}

	text := string(all[2].data)
	for _, line := range []string{"Icon=" + settings.AppID, "StartupWMClass=" + settings.AppID, "Exec=" + binaryName, "Terminal=false"} {
		if !strings.Contains(text, "\n"+line+"\n") {
			t.Errorf("the desktop entry lacks %s", line)
		}
	}
	for _, name := range []string{"en", "pt-BR"} {
		b, err := os.ReadFile(filepath.Join(root, "assets/loc", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var cat map[string]any
		if err := json.Unmarshal(b, &cat); err != nil {
			t.Fatal(err)
		}
		if title, _ := cat["game.title"].(string); title == "" || !strings.Contains(text, "="+title+"\n") {
			t.Errorf("the desktop entry does not name the game %q as %s does", title, name)
		}
	}
	var svg struct {
		XMLName xml.Name
		ViewBox string `xml:"viewBox,attr"`
	}
	if err := xml.Unmarshal(all[3].data, &svg); err != nil || svg.XMLName.Local != "svg" || svg.ViewBox != "0 0 256 256" {
		t.Errorf("icon: %+v, %v", svg, err)
	}

	tool, err := exec.LookPath("desktop-file-validate")
	if err != nil {
		t.Log("desktop-file-validate is not installed; the entry was only checked line by line")
		return
	}
	entry := filepath.Join(t.TempDir(), settings.AppID+".desktop")
	if err := os.WriteFile(entry, all[2].data, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), tool, entry).CombinedOutput(); err != nil || len(out) != 0 {
		t.Errorf("desktop-file-validate: %v\n%s", err, out)
	}
}

// TestReleaseBuildInfo: the shipped binary says it was built for GOAMD64
// v1 without cgo, with -trimpath, by the pinned toolchain, from a commit.
// It names no directory of the machine that built it.
func TestReleaseBuildInfo(t *testing.T) {
	_, binary := release(t)
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	toolchain, err := pinnedToolchain(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkBuild(info, toolchain, true); err != nil {
		t.Error(err)
	}
	if got := setting(info, "GOAMD64"); got != "v1" {
		t.Errorf("GOAMD64=%s, want v1", got)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	dirs := []string{abs, runtime.GOROOT()}
	if home, err := os.UserHomeDir(); err == nil && home != "/" {
		dirs = append(dirs, home+"/")
	}
	for _, dir := range dirs {
		if dir != "" && bytes.Contains(data, []byte(dir)) {
			t.Errorf("the binary holds the path %s", dir)
		}
	}

	// The check itself must refuse what a release may not be.
	for name, change := range map[string]debug.BuildSetting{
		"uncommitted changes":          {Key: "vcs.modified", Value: "true"},
		`GOAMD64 is "v3"`:              {Key: "GOAMD64", Value: "v3"},
		"unexpected build setting":     {Key: "-tags", Value: "dev"},
		`CGO_ENABLED is "1"`:           {Key: "CGO_ENABLED", Value: "1"},
		"no vcs.time":                  {Key: "vcs.time", Value: ""},
		"unexpected build setting GOE": {Key: "GOEXPERIMENT", Value: "x"},
	} {
		bad := *info
		bad.Settings = slices.DeleteFunc(slices.Clone(info.Settings), func(s debug.BuildSetting) bool { return s.Key == change.Key })
		bad.Settings = append(bad.Settings, change)
		if err := checkBuild(&bad, toolchain, false); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: %v", change.Key, change.Value, err)
		}
	}
}

var flagLine = regexp.MustCompile(`(?m)^  -([a-z0-9-]+)`)

// flagsOf returns the flags a binary lists for -h.
func flagsOf(t *testing.T, binary string) []string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), binary, "-h").CombinedOutput()
	if _, ok := errors.AsType[*exec.ExitError](err); err != nil && !ok {
		t.Fatal(err)
	}
	var names []string
	for _, m := range flagLine.FindAllSubmatch(out, -1) {
		names = append(names, string(m[1]))
	}
	if !slices.Contains(names, "version") {
		t.Fatalf("no flags in:\n%s", out)
	}
	return names
}

// devSymbols are the code behind the development flags.
var devSymbols = []string{
	"main.(*benchRun).", "main.(*traversal).",
	module + "/cmd/internal/playback.", module + "/game/session.(*Recorder).",
}

// found returns which of devSymbols the program's symbol table has, with
// the count of symbols.
func found(t *testing.T, binary string) (got []string, count int) {
	t.Helper()
	f, err := elf.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	symbols, err := f.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range devSymbols {
		if slices.ContainsFunc(symbols, func(s elf.Symbol) bool { return strings.HasPrefix(s.Name, want) }) {
			got = append(got, want)
		}
	}
	return got, len(symbols)
}

// devBuild builds the game as build does, with the development flags.
func devBuild(t *testing.T) string {
	t.Helper()
	toolchain, err := pinnedToolchain(root)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "dev")
	if _, err := compile(t.Context(), root, binary, toolchain, "-tags=dev"); err != nil {
		t.Fatal(err)
	}
	return binary
}

// TestReleaseFlags: the release lists, accepts and contains none of the
// development flags. The development build is the control: the same checks
// find them there.
func TestReleaseFlags(t *testing.T) {
	_, binary := release(t)
	dev := devBuild(t)
	if got, _ := found(t, dev); len(got) != len(devSymbols) {
		t.Fatalf("the control has only %q of %q: the check proves nothing", got, devSymbols)
	}
	got, count := found(t, binary)
	if len(got) != 0 {
		t.Errorf("the release contains %q", got)
	}
	needsLinux(t)
	control := flagsOf(t, dev)
	for _, name := range []string{"record", "replay", "bench"} {
		if !slices.Contains(control, name) {
			t.Fatalf("the development build lists %q, not -%s: the check proves nothing", control, name)
		}
	}
	shipped := flagsOf(t, binary)
	for _, name := range []string{"record", "replay", "bench", "sched", "pipeline"} {
		if slices.Contains(shipped, name) {
			t.Errorf("the release lists -%s", name)
		}
		out, err := exec.CommandContext(t.Context(), binary, "-"+name+"=x").CombinedOutput()
		if err == nil || !bytes.Contains(out, []byte("flag provided but not defined: -"+name)) {
			t.Errorf("-%s: %v\n%s", name, err, out)
		}
	}
	dropped := slices.DeleteFunc(control, func(s string) bool { return slices.Contains(shipped, s) })
	t.Logf("%d symbols; flags %q; only in development builds: %q", count, shipped, dropped)
}

// sandbox returns a command that sees the system, the directory dir as
// /game, read-only, the directory home as /home/marisol, and nothing else of
// this machine: no checkout, no module cache, no network, no graphics
// card. Where bwrap does not work, the command runs in dir with the same
// environment and nothing is hidden; the binary names no directory of the
// checkout either way (TestReleaseBuildInfo).
func sandbox(t *testing.T, dir, home string, env []string, args ...string) *exec.Cmd {
	t.Helper()
	box := []string{"--unshare-all", "--die-with-parent", "--clearenv", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--perms", "1777", "--dir", "/tmp/.X11-unix",
		"--ro-bind", "/usr", "/usr", "--ro-bind", "/etc", "/etc",
		"--ro-bind", dir, "/game", "--bind", home, "/home/marisol", "--chdir", "/game",
		"--setenv", "HOME", "/home/marisol", "--setenv", "USER", "marisol", "--setenv", "PATH", "/usr/bin"}
	for _, link := range []string{"bin", "lib", "lib64", "sbin"} {
		if to, err := os.Readlink("/" + link); err == nil {
			box = append(box, "--symlink", to, "/"+link)
		} else {
			box = append(box, "--ro-bind-try", "/"+link, "/"+link)
		}
	}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		box = append(box, "--setenv", k, v)
	}
	if out, err := exec.Command("bwrap", append(slices.Clone(box), "/usr/bin/true")...).CombinedOutput(); err != nil {
		t.Logf("not hidden from the checkout: bwrap: %v %s", err, out)
		// Found by the path from here, started in dir.
		name := args[0]
		if strings.HasPrefix(name, "./") {
			name = filepath.Join(dir, name)
		}
		cmd := exec.CommandContext(t.Context(), name, args[1:]...)
		cmd.Dir = dir
		cmd.Env = append([]string{"HOME=" + home, "USER=marisol", "PATH=" + os.Getenv("PATH")}, env...)
		return cmd
	}
	return exec.CommandContext(t.Context(), "bwrap", append(box, args...)...)
}

// onlyBinary returns a directory that holds the binary and nothing else.
func onlyBinary(t *testing.T) string {
	t.Helper()
	_, binary := release(t)
	return filepath.Dir(binary)
}

// playUntilMenu starts the game, sends it the signal in $1 once the main
// menu is up, and ends with its exit status. TERM is what a logout sends.
const playUntilMenu = `
log=$HOME/.local/state/` + settings.AppID + `/waterworks.log
seen=$(grep -c 'msg="main menu"' "$log" 2>/dev/null)
./` + binaryName + ` -platform=x11 -preset=Low &
pid=$!
for i in $(seq 600); do
	[ "$(grep -c 'msg="main menu"' "$log" 2>/dev/null)" -gt "${seen:-0}" ] && break
	kill -0 $pid 2>/dev/null || break
	sleep 0.1
done
kill -$1 $pid
wait $pid
`

// TestReleaseHasNoExtraFiles: the archive adds only a desktop entry and an
// icon (TestLinuxArchive), and the game needs neither. The binary alone, in
// a sandbox without the checkout, reports its version, prints its paths
// and, on a virtual display, reaches the main menu and quits cleanly.
func TestReleaseHasNoExtraFiles(t *testing.T) {
	needsLinux(t)
	dir := onlyBinary(t)
	home := t.TempDir()
	out, err := sandbox(t, dir, home, nil, "./"+binaryName, "-version").Output()
	if err != nil || !bytes.Contains(out, []byte(`"revision"`)) {
		t.Fatalf("-version: %v %s", err, out)
	}
	out, err = sandbox(t, dir, home, nil, "./"+binaryName, "-print-paths").Output()
	if err != nil {
		t.Fatal(err)
	}
	var paths map[string]string
	if err := json.Unmarshal(out, &paths); err != nil {
		t.Fatal(err)
	}
	state := paths["State"]
	if !strings.HasSuffix(state, "/.local/state/"+settings.AppID) ||
		paths["Logs"] != state+"/waterworks.log" || paths["CrashBundles"] != state+"/crashes" {
		t.Errorf("paths %v", paths)
	}

	t.Run("menu", func(t *testing.T) {
		log := string(playRelease(t, dir, home, "TERM"))
		for _, want := range []string{`msg=started version=`, `msg="main menu"`, `msg="quitting on signal"`, `msg=ended`} {
			if !strings.Contains(log, want) {
				t.Errorf("the log lacks %s:\n%s", want, log)
			}
		}
		if left := crashFolders(t, home); len(left) != 0 {
			t.Errorf("crash folders %v", left)
		}
		for line := range strings.Lines(log) {
			if strings.Contains(line, `msg="main menu"`) {
				t.Logf("%s", line)
			}
		}
	})
}

func crashFolders(t *testing.T, home string) []string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(home, ".local/state", settings.AppID, "crashes", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// playRelease runs playUntilMenu for the release binary alone and returns
// the game's log.
func playRelease(t *testing.T, dir, home, signal string) []byte {
	t.Helper()
	if testing.Short() {
		t.Skip("opens a window on a virtual display")
	}
	const icd = "/usr/share/vulkan/icd.d/lvp_icd.x86_64.json"
	if _, err := os.Stat(icd); err != nil {
		t.Skip("needs Mesa's lavapipe")
	}
	if _, err := exec.LookPath("xvfb-run"); err != nil {
		t.Skip("needs xvfb-run")
	}
	// Without GLX: the X server aborts when it loads a vendor's driver and
	// finds no card in the sandbox.
	cmd := sandbox(t, dir, home, []string{"VK_DRIVER_FILES=" + icd, "GOGPU_GRAPHICS_API=vulkan"},
		"xvfb-run", "-a", "-s", "-screen 0 1280x720x24 -nolisten tcp -extension GLX", "sh", "-c", playUntilMenu, "sh", signal)
	out, err := cmd.CombinedOutput()
	if code := cmd.ProcessState.ExitCode(); code != map[string]int{"TERM": 0, "QUIT": 2}[signal] {
		t.Fatalf("exit %d: %v\n%.4000s", code, err, out)
	}
	log, err := os.ReadFile(filepath.Join(home, ".local/state", settings.AppID, "waterworks.log"))
	if err != nil {
		t.Fatal(err)
	}
	return log
}

// TestReleaseCrash: the release binary itself leaves a crash folder. It has
// no switch that panics, so the test asks the Go runtime for the same
// fatal dump with SIGQUIT; cmd/game forces the panics. The next launch
// completes the folder, which then names neither the home directory nor
// the user.
func TestReleaseCrash(t *testing.T) {
	needsLinux(t)
	dir, home := onlyBinary(t), filepath.Join(t.TempDir(), "marisol")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	playRelease(t, dir, home, "QUIT")
	playRelease(t, dir, home, "TERM")
	all := crashFolders(t, home)
	if len(all) != 1 {
		t.Fatalf("crash folders %v", all)
	}
	for name, want := range map[string]string{"output.txt": "SIGQUIT: quit", "build.txt": "version ", "log-tail.txt": `msg="main menu"`} {
		b, err := os.ReadFile(filepath.Join(all[0], name))
		if err != nil || !bytes.Contains(b, []byte(want)) {
			t.Errorf("%s: %v, want %q in\n%.1000s", name, err, want, b)
		}
		if bytes.Contains(b, []byte("marisol")) {
			t.Errorf("%s names the player", name)
		}
	}
}

// TestPlaythroughFromPak is refgame.playthrough from the embedded pak
// (M6.7). Only development builds can play a scenario, so this is the
// release build with that tag. It plays from the south gate to the credits
// in the sandbox, with nothing but the binary and the scenario. Then one
// byte of the Keeper's model inside the binary is changed, and the game
// refuses to start, which shows that the run reads that pak.
func TestPlaythroughFromPak(t *testing.T) {
	needsLinux(t)
	data, err := os.ReadFile(devBuild(t))
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(filepath.Join(root, "game/content/waterworks.pak"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(data, file) != 1 {
		t.Fatal("the binary does not hold the pak exactly once")
	}
	packed, err := content.Open()
	if err != nil {
		t.Fatal(err)
	}
	// The simulation takes the Keeper's skeleton and clips from this entry.
	keeper, err := packed.Read(assets.MustParseGUID("4c949a24-9da1-5350-8bc0-ad4fcf84e211"))
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(data, keeper)
	if at < 0 {
		t.Fatal("the binary does not hold the Keeper")
	}
	scenario, err := os.ReadFile(filepath.Join(root, "testdata/scenarios/refgame/playthrough.json"))
	if err != nil {
		t.Fatal(err)
	}
	play := func(program []byte) ([]byte, error) {
		dir := t.TempDir()
		if err := errors.Join(os.WriteFile(filepath.Join(dir, binaryName), program, 0o755),
			os.WriteFile(filepath.Join(dir, "playthrough.json"), scenario, 0o644)); err != nil {
			t.Fatal(err)
		}
		return sandbox(t, dir, t.TempDir(), nil, "./"+binaryName, "-scenario=playthrough.json").CombinedOutput()
	}
	out, err := play(data)
	if err != nil || !regexp.MustCompile(`ticks=\d{4,} hash=[0-9a-f]{16}`).Match(out) {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("%s", bytes.TrimSpace(out))
	data[at+len(keeper)/2] ^= 1
	if out, err := play(data); err == nil || !bytes.Contains(out, []byte("checksum")) {
		t.Errorf("the game played from a damaged pak: %v\n%s", err, out)
	} else {
		t.Logf("damaged: %s", bytes.TrimSpace(out))
	}
}

func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// git runs git in dir without the developer's configuration.
func git(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	const at = "2026-12-14T12:00:00Z"
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_AUTHOR_DATE="+at,
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com", "GIT_COMMITTER_DATE="+at)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %v", args[0], err)
	}
	return out
}

// checkout copies the working tree's sources to dir and commits them
// there, so each copy has the same commit.
func checkout(t *testing.T, dir string) {
	t.Helper()
	for name := range strings.SplitSeq(string(git(t, root, "ls-files", "-z", "-co", "--exclude-standard")), "\x00") {
		from := filepath.Join(root, name)
		st, err := os.Lstat(from)
		if name == "" || errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if st.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(from)
			if err := errors.Join(err, os.Symlink(link, to)); err != nil {
				t.Fatal(err)
			}
			continue
		}
		b, err := os.ReadFile(from)
		if err := errors.Join(err, os.WriteFile(to, b, st.Mode().Perm())); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "release")
}

// TestReproducibleRelease is M6.11's rebuild: the sources in two clean
// directories, each with an empty build cache, its pak baked again from
// assets/ and its archive built by its own cmd/release. The paks, the
// archives and their SHA-256 are equal.
func TestReproducibleRelease(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the game twice from nothing")
	}
	var paks, archives [2][]byte
	for i, dir := range []string{filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "some", "deeper", "path b")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		checkout(t, dir)
		cache, out := t.TempDir(), t.TempDir()
		run := func(args ...string) {
			t.Helper()
			cmd := exec.CommandContext(t.Context(), "go", args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOFLAGS=", "GOCACHE="+cache,
				// The zone and the file mask of the machine must not show.
				fmt.Sprintf("TZ=%s", []string{"UTC", "Asia/Tokyo"}[i]))
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, b)
			}
		}
		start := time.Now()
		pak := filepath.Join(dir, "game/content/waterworks.pak")
		if err := os.Remove(pak); err != nil {
			t.Fatal(err)
		}
		// The bake's command does not import the package that embeds the
		// pak, so it runs without one.
		run("generate", "./game/content")
		b, err := os.ReadFile(pak)
		if err != nil {
			t.Fatal(err)
		}
		paks[i] = b
		if s := git(t, dir, "status", "--porcelain"); len(s) != 0 {
			t.Fatalf("baking changed the checkout: go generate ./game/content and commit\n%s", s)
		}
		// Without -allow-modified: the checkout is clean.
		run("run", "./cmd/release", "-out", out)
		names, err := filepath.Glob(filepath.Join(out, "*"))
		if err != nil || len(names) != 1 {
			t.Fatalf("archives %v, %v", names, err)
		}
		if archives[i], err = os.ReadFile(names[0]); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: pak %s, %s %s, in %v", dir, sum(paks[i]), filepath.Base(names[0]), sum(archives[i]), time.Since(start).Round(time.Second))
	}
	if !bytes.Equal(paks[0], paks[1]) {
		t.Error("the paks differ")
	}
	if !bytes.Equal(archives[0], archives[1]) {
		t.Error("the archives differ")
	}
}

func TestNativeReleaseToolchain(t *testing.T) {
	dir := t.TempDir()
	for _, pin := range []string{"go1.27.1", "go1.27.2", ""} {
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/test\ntoolchain "+pin+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		got, err := pinnedToolchain(dir)
		if pin == "go1.27.1" {
			if err != nil || got != "go1.27.5-trogon13" {
				t.Fatalf("release compiler = %q, %v", got, err)
			}
		} else if err == nil {
			t.Errorf("accepted unsupported bootstrap %q", pin)
		}
	}
}
