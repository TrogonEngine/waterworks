package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	diag "github.com/trogonengine/trogon/diagnostics"
	"github.com/trogonengine/waterworks/cmd/internal/buildinfo"
	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

const crashChildEnv = "WATERWORKS_CRASH_CHILD"

// TestCrashChild is the process the crash tests start. It opens the
// reports as runClient does and plays a session without a window. The
// variable says how the run ends.
func TestCrashChild(t *testing.T) {
	mode := os.Getenv(crashChildEnv)
	if mode == "" {
		t.Skip("child of the crash tests")
	}
	home, _ := os.UserHomeDir()
	paths, err := core.PreparePaths(settings.AppID, nil)
	if err != nil {
		t.Fatal(err)
	}
	reports, log := openReports(paths, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	defer reports.onPanic()
	log.Info("settings", "dir", home+"/.config/game", "user", os.Getenv("USER"))
	boom := fmt.Errorf("boom: open %s/secret: denied to %s", home, os.Getenv("USER"))
	if mode == "startup" {
		panic(boom)
	}
	sim, err := session.NewStreaming(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	var dc diag.Config
	(&development{}).observe(&dc, nil)
	app := core.NewApp(reports.attach(dc, func() *session.Session { return sim }, func() bool { return true }))
	hold := make(chan struct{})
	if err := app.AddSystem(core.Update, core.System{Name: "test.play", Run: func(*core.SystemCtx) {
		if err := sim.Step(session.Frame{Tick: sim.Tick() + 1, Forward: 1}); err != nil {
			t.Error(err)
		}
		if sim.Tick() < 20 {
			return
		}
		switch mode {
		case "frame":
			panic(boom)
		case "goroutine":
			time.AfterFunc(0, func() { panic(boom) })
			<-hold
		case "exit":
			os.Exit(9) // as a killed game: no crash, no shutdown
		case "error":
			app.RequestQuit()
		}
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	_ = reports.drive(func() error {
		// The window shuts the app down while a panic unwinds.
		defer app.Shutdown()
		if err := (core.ManualDriver{Frames: 60}).Drive(t.Context(), app); err != nil {
			return err
		}
		if mode == "error" {
			return fmt.Errorf("device lost: %w", boom)
		}
		return nil
	})
	reports.close(nil)
}

// player is a home directory and a user name that a crash must not show.
type player struct{ home, user, state string }

func newPlayer(t *testing.T) player {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home", "marisol")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	return player{home, "marisol", filepath.Join(home, ".local/state", settings.AppID)}
}

func (p player) env() []string {
	env := []string{"HOME=" + p.home, "USER=" + p.user, "LOGNAME=" + p.user}
	for _, k := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		env = append(env, k+"=")
	}
	return append(os.Environ(), env...)
}

// crash runs the child in binary until it ends by itself with exit status
// code.
func (p player) crash(t *testing.T, binary, mode string, code int) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestCrashChild$")
	cmd.Env = append(p.env(), crashChildEnv+"="+mode)
	out, err := cmd.CombinedOutput()
	got := 0
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		got = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if got != code {
		t.Fatalf("%s child exited %d, want %d:\n%.3000s", mode, got, code, out)
	}
	return out
}

// folders returns the crash folders.
func (p player) folders(t *testing.T) []string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(p.state, crashDir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	// A development build may also record a slow first frame here.
	all = slices.DeleteFunc(all, func(name string) bool { return strings.HasPrefix(filepath.Base(name), "hitch-") })
	return all
}

// folder returns the only crash folder, with its files by name.
func (p player) folder(t *testing.T, kind string) map[string][]byte {
	t.Helper()
	all := p.folders(t)
	if len(all) != 1 || !strings.HasPrefix(filepath.Base(all[0]), kind+"-") {
		t.Fatalf("want one %s folder, got %v", kind, all)
	}
	entries, err := os.ReadDir(all[0])
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(all[0], e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = b
	}
	return files
}

// wantFiles checks for a text in each named file.
func wantFiles(t *testing.T, files map[string][]byte, want map[string]string) {
	t.Helper()
	for name, text := range want {
		if b, ok := files[name]; !ok || !bytes.Contains(b, []byte(text)) {
			t.Errorf("%s (present: %v) lacks %q:\n%.600s", name, ok, text, b)
		}
	}
}

// TestCrashBundle: a panic in the frame loop leaves one folder with the
// panic and its stack, the log tail, a flight trace, the build with the
// version the main menu shows, and the replay header.
func TestCrashBundle(t *testing.T) {
	p := newPlayer(t)
	p.crash(t, os.Args[0], "frame", crashExit)
	files := p.folder(t, "crash")
	label := buildinfo.Current().Label()
	wantFiles(t, files, map[string]string{
		diag.BundleReport:       "panic: boom: open ~/secret",
		diag.BundleBuild:        "version " + label + "\n",
		diag.BundleLogTail:      "msg=crashed panic=\"boom",
		diag.BundleReplayHeader: `"Seed": 42`,
		diag.BundleTrace:        "go 1.",
	})
	// The stack must show the system that failed, not only the report.
	if !bytes.Contains(files[diag.BundleReport], []byte("cmd/game.TestCrashChild.func")) {
		t.Errorf("no panicking frame in the report:\n%.2000s", files[diag.BundleReport])
	}
	var h struct {
		Label   string
		Tick    uint64
		PakHash string
	}
	// The 20th tick panicked, so 19 frames completed.
	if err := json.Unmarshal(files[diag.BundleReplayHeader], &h); err != nil || h.Label != label || h.Tick != 19 || len(h.PakHash) != 64 {
		t.Errorf("replay header %+v, %v", h, err)
	}
	t.Logf("%d files, trace %d bytes", len(files), len(files[diag.BundleTrace]))
}

// TestCrashBundleEndings: what each other way to die leaves behind, now
// and after the next launch.
func TestCrashBundleEndings(t *testing.T) {
	t.Run("startup", func(t *testing.T) {
		p := newPlayer(t)
		p.crash(t, os.Args[0], "startup", crashExit)
		wantFiles(t, p.folder(t, "crash"), map[string]string{
			diag.BundleReport: "panic: boom", diag.BundleReplayHeader: "no session yet", diag.BundleTrace: "go 1.",
		})
	})
	t.Run("loop error", func(t *testing.T) {
		p := newPlayer(t)
		p.crash(t, os.Args[0], "error", 0)
		wantFiles(t, p.folder(t, "error"), map[string]string{diag.BundleReport: "error: device lost", diag.BundleLogTail: "started"})
	})
	// The runtime reports a panic on another goroutine, raw. The next
	// launch redacts it and adds the log of the run that died.
	t.Run("goroutine", func(t *testing.T) {
		p := newPlayer(t)
		p.crash(t, os.Args[0], "goroutine", crashExit)
		wantFiles(t, p.folder(t, "fatal"), map[string]string{diag.BundleFatalOutput: "panic: ", diag.BundleBuild: "version "})
		p.crash(t, os.Args[0], "end", 0)
		files := p.folder(t, "fatal")
		wantFiles(t, files, map[string]string{
			diag.BundleFatalOutput: "boom: open ~/secret", diag.BundleLogTail: "msg=settings dir=~/.config/game",
		})
		if n := bytes.Count(files[diag.BundleLogTail], []byte("msg=started")); n != 1 {
			t.Errorf("the log tail covers %d launches, want the one that died", n)
		}
		p.leaks(t, files)
	})
	t.Run("killed", func(t *testing.T) {
		p := newPlayer(t)
		p.crash(t, os.Args[0], "exit", 9)
		if n := len(p.folders(t)); n != 1 {
			t.Fatalf("%d folders from a killed game, want the runtime's empty one", n)
		}
		p.crash(t, os.Args[0], "end", 0)
		if all := p.folders(t); len(all) != 0 {
			t.Fatalf("left %v", all)
		}
	})
}

// leaks fails for every file that holds the home path or the user name.
func (p player) leaks(t *testing.T, files map[string][]byte) {
	t.Helper()
	for name, b := range files {
		for _, secret := range []string{p.home, p.user} {
			if i := bytes.Index(b, []byte(secret)); i >= 0 {
				t.Errorf("%s holds %q: ...%q", name, secret, b[max(0, i-60):min(len(b), i+60)])
			}
		}
	}
}

// TestCrashBundleRedactsHome: no file of a crash folder holds the home
// path or the user name, the trace included, though the panic and the log
// name both.
func TestCrashBundleRedactsHome(t *testing.T) {
	for _, mode := range []string{"startup", "frame", "error"} {
		t.Run(mode, func(t *testing.T) {
			p := newPlayer(t)
			code := crashExit
			kind := "crash"
			if mode == "error" {
				code, kind = 0, "error"
			}
			p.crash(t, os.Args[0], mode, code)
			files := p.folder(t, kind)
			if !bytes.Contains(files[diag.BundleReport], []byte("denied to <user>")) {
				t.Errorf("the report does not show the redacted panic:\n%.600s", files[diag.BundleReport])
			}
			p.leaks(t, files)
		})
	}
	// A release builds with -trimpath, so the stacks of a real player's
	// crash hold no source path. This run has the developer's real home,
	// where the sources are.
	t.Run("trimpath", func(t *testing.T) {
		if testing.Short() {
			t.Skip("links the tests again")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		user := filepath.Base(home)
		if len(user) < 3 {
			t.Skipf("user name %q is too short to look for", user)
		}
		binary := filepath.Join(t.TempDir(), "game.test")
		if out, err := exec.Command("go", "test", "-c", "-trimpath", "-o", binary, ".").CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		state := t.TempDir()
		p := player{home: home, user: user, state: filepath.Join(state, settings.AppID)}
		for _, k := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
			t.Setenv(k, state)
		}
		cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestCrashChild$")
		cmd.Env = append(os.Environ(), "USER="+user, crashChildEnv+"=frame")
		if out, err := cmd.CombinedOutput(); cmd.ProcessState.ExitCode() != crashExit {
			t.Fatalf("%v\n%.2000s", err, out)
		}
		files := p.folder(t, "crash")
		p.leaks(t, files)
		t.Logf("%d files clean of %s", len(files), home)
	})
}

// TestReleaseLogRotation: the game's log stays at 3 files of 5 MiB with
// the newest line in waterworks.log, the default loggers reach it, and a
// launch keeps the 10 newest crash folders.
func TestReleaseLogRotation(t *testing.T) {
	paths := core.UserPaths{State: t.TempDir()}
	// Give retention real diagnostic bundles, with deterministic timestamps.
	writer := diag.New(diag.Config{Dir: filepath.Join(paths.State, crashDir), Bundles: true, KeepBundles: 14, Stderr: io.Discard})
	for i := range 14 {
		bundle, err := writer.ReportError("crash", errors.New("previous run"))
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(paths.State, crashDir, fmt.Sprintf("crash-20261214-1000%02d.000-f1-p1", i))
		if err := os.Rename(bundle, dir); err != nil {
			t.Fatal(err)
		}
		// diagnostics prunes only the bundles it wrote, which carry this marker.
		if err := os.WriteFile(filepath.Join(dir, ".trogon-crash-bundle"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reports, log := openReports(paths, slog.New(slog.DiscardHandler))
	text := strings.Repeat("water ", 160)
	for i := range 20 << 10 { // about 20 MiB
		log.Info(text, "line", i)
	}
	slog.Info("last line", "token", "hunter2hunter2")
	reports.close(nil)

	files, err := filepath.Glob(filepath.Join(paths.State, "*.log"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if st.Size() > 5<<20 || st.Size() < 4<<20 && st.Name() != "waterworks.log" {
			t.Errorf("%s is %d bytes", st.Name(), st.Size())
		}
		names = append(names, st.Name())
	}
	if want := []string{"waterworks.1.log", "waterworks.2.log", "waterworks.log"}; !slices.Equal(names, want) {
		t.Fatalf("log files %v, want %v", names, want)
	}
	b, err := os.ReadFile(filepath.Join(paths.State, "waterworks.log"))
	if err != nil || !bytes.Contains(b, []byte("last line")) || bytes.Contains(b, []byte("hunter2")) {
		t.Errorf("newest file: %v, ends %q", err, b[max(0, len(b)-200):])
	}
	kept, err := filepath.Glob(filepath.Join(paths.State, crashDir, "*"))
	if err != nil || len(kept) != 10 || !strings.Contains(kept[0], "100004") {
		t.Errorf("kept %d crash folders from %v, %v", len(kept), kept, err)
	}
}

// TestPrintPaths: -print-paths names the log and the crash folders beside
// the M3.18 table, where the game really writes them.
func TestPrintPaths(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/home/ana/.cache")
	p, err := core.ResolvePaths("linux", settings.AppID, "/home/ana", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(writtenPaths(p))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	state := "/home/ana/.local/state/" + settings.AppID
	for k, want := range map[string]string{
		"Saves":        "/home/ana/.local/share/" + settings.AppID + "/saves",
		"Settings":     "/home/ana/.config/" + settings.AppID,
		"Cache":        "/home/ana/.cache/" + settings.AppID,
		"State":        state,
		"Lock":         state + "/" + settings.AppID + ".lock",
		"Logs":         state + "/waterworks.log",
		"CrashBundles": state + "/crashes",
		"GPUCache":     "/home/ana/.cache/gogpu",
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
}

// TestNoSaveInsideATick: a panic inside a tick shuts the client down with
// a step the journal has not recorded. Quitting then keeps the last save.
func TestNoSaveInsideATick(t *testing.T) {
	prefs := settings.Defaults("en")
	sim, err := session.NewStreaming(1, prefs)
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	j, err := save.NewJournal(sim, true, prefs)
	if err != nil {
		t.Fatal(err)
	}
	s := newSaver(j, t.TempDir(), "test", slog.New(slog.DiscardHandler))
	writes := 0
	s.write = func(save.Slot, []byte) error { writes++; return nil }
	if err := j.Step(session.Frame{Tick: 1}); err != nil {
		t.Fatal(err)
	}
	s.save()
	if err := sim.Step(session.Frame{Tick: 2}); err != nil {
		t.Fatal(err)
	}
	s.save()
	if !s.wait(5*time.Second) || writes != 1 {
		t.Fatalf("%d saves written, want only the one at the tick boundary", writes)
	}
}
