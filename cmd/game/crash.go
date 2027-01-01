//go:build !js

package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/trace"
	"strings"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/perf"
	diag "github.com/trogonengine/trogon/diagnostics"
	"github.com/trogonengine/waterworks/cmd/internal/buildinfo"
	"github.com/trogonengine/waterworks/game/session"
)

// What a running game leaves in the state directory (§15.19): the release
// log, and one folder for each crash. The module diagnostics writes both;
// this file ties them to the game and covers what the module cannot see
// from inside the frame.
//
// A crash folder never leaves the machine. The module asks for the
// player's consent only when an upload hook is registered
// (diag.Config.Upload), and the game registers none, so it has no consent
// screen. A change that adds a hook must add the screen with it.
const (
	logName     = "waterworks" // waterworks.log, then waterworks.1.log, ...
	logTailSize = 64 << 10
	crashDir    = "crashes"
	crashExit   = 2 // what the Go runtime exits with after a panic
)

// userPaths is the -print-paths table: every place the game writes. Logs
// and CrashBundles lie under State (§11). GPUCache holds the compiled
// pipelines. The graphics library writes it, shares it between games and
// rebuilds it when it is missing.
type userPaths struct {
	core.UserPaths
	Logs         string
	CrashBundles string
	GPUCache     string
}

func writtenPaths(p core.UserPaths) userPaths {
	paths := userPaths{UserPaths: p, Logs: filepath.Join(p.State, logName+".log"), CrashBundles: filepath.Join(p.State, crashDir)}
	if dir, err := os.UserCacheDir(); err == nil {
		paths.GPUCache = filepath.Join(dir, "gogpu")
	}
	return paths
}

// crashReports keeps the release log and writes the crash folders.
type crashReports struct {
	log    *slog.Logger
	file   *diag.LogFile // nil when the file could not be opened
	dir    string
	flight *trace.FlightRecorder // nil when another one is running
	plugin *diag.Plugin          // a bare one until the app has its own
	header atomic.Pointer[core.ReplayHeader]
	tick   atomic.Uint64 // after the last completed frame
	frames atomic.Uint64
	opened time.Time
	stderr *os.File
	undo   func() // restores the process-wide stderr and loggers
}

// openReports opens the log in the state directory and finishes the
// folders of earlier crashes. Call it with the instance lock held: the
// log and the crash folders have one writer. The returned logger writes
// to stderr and to the file. Without a writable file the game still runs.
func openReports(paths core.UserPaths, stderr *slog.Logger) (*crashReports, *slog.Logger) {
	where := writtenPaths(paths)
	r := &crashReports{log: stderr, dir: where.CrashBundles, stderr: os.Stderr, opened: time.Now(), undo: func() {}}
	r.plugin = diag.New(r.config(diag.Config{}))
	file, err := diag.OpenLogFile(filepath.Dir(where.Logs), logName, 0, 0)
	if err != nil {
		stderr.Warn("no release log", "error", err)
	} else {
		r.file = file
		r.log = slog.New(core.NewRedactHandler(slog.NewMultiHandler(stderr.Handler(), slog.NewTextHandler(file, nil))))
	}
	// The log still ends with the previous run.
	r.finishFatal()
	if r.file != nil {
		r.capture()
	}
	// The module's own recorder stops when the app shuts down, and the
	// window shuts the app down while a panic unwinds. This one outlives
	// the window. Always on: in paired soaks it added 50 allocations and
	// 18 KiB a frame, and nothing to frame times or collector pauses.
	flight := trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: diag.DefaultFlightTraceAge})
	if err := flight.Start(); err != nil {
		r.log.Warn("no flight trace", "error", err)
	} else {
		r.flight = flight
	}
	b := buildinfo.Current()
	r.log.Info("started", "version", b.Label(), "go", b.Go, "os", b.OS, "arch", b.Arch)
	return r, r.log
}

// capture sends what other packages print to the default loggers and to
// os.Stderr into the log too. A desktop entry discards stderr, and the
// window reports the stack of a panic on its render thread only there.
func (r *crashReports) capture() {
	old, out, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(r.log)
	loggers := func() {
		slog.SetDefault(old)
		log.SetOutput(out)
		log.SetFlags(flags)
	}
	r.undo = loggers
	from, to, err := os.Pipe()
	if err != nil {
		r.log.Warn("stderr is not logged", "error", err)
		return
	}
	copier := core.NewTaskGroup(context.Background(), "waterworks.stderr", nil)
	if err := copier.Go("copy", func(context.Context) error {
		_, err := io.Copy(tee{r.stderr, r.file}, from)
		return errors.Join(err, from.Close())
	}); err != nil {
		r.log.Warn("stderr is not logged", "error", err)
		return
	}
	os.Stderr = to
	r.undo = func() {
		loggers()
		os.Stderr = r.stderr
		_ = to.Close()
		_ = copier.Shutdown(time.Second)
	}
}

// tee writes to both and never fails: a full disk or a closed terminal
// must not block whoever prints.
type tee struct{ a, b io.Writer }

func (t tee) Write(p []byte) (int, error) {
	_, _ = t.a.Write(p)
	_, _ = t.b.Write(p)
	return len(p), nil
}

// config turns crash folders on in c.
func (r *crashReports) config(c diag.Config) diag.Config {
	c.Dir = r.dir
	c.Bundles, c.Redact, c.FatalOutput = true, true, true
	c.Version = buildinfo.Current().Label()
	c.Stderr = r.stderr // not the log, which a report would fill
	c.ReplayHeader = r.replayHeader
	c.LogTail = func() []byte {
		// The report's folder exists by now, and is the newest one.
		if all := r.plugin.Bundles(); len(all) > 0 {
			r.writeTrace(all[0])
		}
		if r.file == nil {
			return nil
		}
		return r.file.Tail(logTailSize)
	}
	return c
}

// attach returns the app's diagnostics plugin, which reports crashes from
// now on, and follows the session live returns for the replay header: a load
// or a new game replaces it. It logs when ready first holds after a frame:
// the main menu is on the screen.
func (r *crashReports) attach(c diag.Config, live func() *session.Session, ready func() bool) *diag.Plugin {
	var sim *session.Session
	follow := func() {
		if s := live(); s != sim {
			h := s.Header()
			sim = s
			r.header.Store(&h)
		}
	}
	follow()
	observe, menu := c.OnFrame, false
	c.OnFrame = func(f perf.FrameStats) {
		follow()
		r.tick.Store(sim.Tick())
		r.frames.Add(1)
		if !menu && ready() {
			menu = true
			r.log.Info("main menu", "after", time.Since(r.opened).Round(time.Millisecond))
		}
		if observe != nil {
			observe(f)
		}
	}
	r.plugin = diag.New(r.config(c))
	return r.plugin
}

// replayHeader describes the session for a crash folder. It runs on the
// goroutine that reports, so it reads only what attach published.
func (r *crashReports) replayHeader() []byte {
	h := r.header.Load()
	if h == nil {
		return []byte("no session yet\n")
	}
	b, err := json.MarshalIndent(struct {
		Label string
		// Tick is the last one before the crash whose frame completed.
		Tick    uint64
		PakHash string
		core.ReplayHeader
	}{buildinfo.Current().Label(), r.tick.Load(), hex.EncodeToString(h.PakHash[:]), *h}, "", "  ")
	if err != nil {
		return []byte(err.Error() + "\n")
	}
	return append(b, '\n')
}

func (r *crashReports) writeTrace(bundle string) {
	if r.flight == nil {
		return
	}
	var buf bytes.Buffer
	if _, err := r.flight.WriteTo(&buf); err != nil {
		r.log.Error("no flight trace", "error", err)
		return
	}
	if err := os.WriteFile(filepath.Join(bundle, diag.BundleTrace), buf.Bytes(), 0o600); err != nil {
		r.log.Error("no flight trace", "error", err)
	}
}

// drive runs the window loop. A panic in it, or an error after the first
// frame such as a lost device or client.fail, leaves a crash folder.
func (r *crashReports) drive(loop func() error) error {
	defer r.onPanic()
	err := loop()
	if err != nil && r.frames.Load() > 0 && !stopped(err) {
		// The name's first part must have no dash, or the module does not
		// count the folder against its cap.
		_, _ = r.plugin.ReportError("error", err)
	}
	return err
}

// stopped reports an error of a run that was told to end.
func stopped(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// onPanic writes the crash folder of a panic and ends the process. Defer
// it directly. It exits instead of panicking on: the deferred calls left
// would close a session that stopped in the middle of a tick.
func (r *crashReports) onPanic() {
	v := recover()
	if v == nil {
		return
	}
	r.undo() // what was printed is in the log now
	r.log.Error("crashed", "panic", v)
	r.report(v)
	// The folder holds the panic and every stack, redacted. The runtime's
	// copy would hold them as they are.
	if p := r.plugin.FatalOutputPath(); p != "" {
		_ = os.RemoveAll(filepath.Dir(p))
	}
	os.Exit(crashExit)
}

func (r *crashReports) report(v any) {
	defer func() { _ = recover() }() // ReportPanic panics on with v
	defer r.plugin.ReportPanic()
	panic(v)
}

// close logs how the run ended and closes the log.
func (r *crashReports) close(err error) {
	if err != nil {
		r.log.Error("ended", "error", err)
	} else {
		r.log.Info("ended")
	}
	if r.flight != nil {
		r.flight.Stop()
	}
	r.undo()
	if r.file != nil {
		_ = r.file.Close()
	}
}

// finishFatal completes what the runtime wrote for an earlier run that
// died outside the frame loop: a fatal error, or a panic on another
// goroutine. The runtime writes the text as it is, and nothing of the game
// runs after it, so the redaction and the log tail wait until now. A
// folder without runtime output is left from a killed process and goes.
func (r *crashReports) finishFatal() {
	for _, dir := range r.plugin.Bundles() {
		if !strings.HasPrefix(filepath.Base(dir), "fatal-") {
			continue
		}
		tail := filepath.Join(dir, diag.BundleLogTail)
		if _, err := os.Stat(tail); err == nil {
			continue // finished
		}
		output := filepath.Join(dir, diag.BundleFatalOutput)
		b, err := os.ReadFile(output)
		if _, text, ok := strings.Cut(string(b), "== runtime output ==\n"); err == nil && ok && strings.TrimSpace(text) == "" {
			_ = os.RemoveAll(dir)
			continue
		}
		write := func(name string, data []byte) {
			if err := os.WriteFile(name, []byte(redactPersonal(string(data))), 0o600); err != nil {
				r.log.Error("crash folder not finished", "error", err)
			}
		}
		write(output, b)
		var last []byte
		if r.file != nil {
			last = r.file.Tail(logTailSize)
		}
		write(tail, last)
	}
	for i, dir := range r.plugin.Bundles() {
		if i >= diag.DefaultKeepBundles {
			_ = os.RemoveAll(dir)
		}
	}
}

// redactPersonal hides the player's home directory and user name, as the
// module does in the folders it writes itself.
func redactPersonal(s string) string {
	home, _ := os.UserHomeDir()
	user := filepath.Base(home)
	for _, k := range []string{"USER", "LOGNAME", "USERNAME"} {
		if v := os.Getenv(k); v != "" {
			user = v
			break
		}
	}
	return diag.RedactPersonal(s, home, user)
}
