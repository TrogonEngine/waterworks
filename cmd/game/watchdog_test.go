package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/script"
)

func TestRunawayScriptRelease(t *testing.T) {
	const key = "GOD3_TEST_SCRIPT_WATCHDOG_DIR"
	if dir := os.Getenv(key); dir != "" {
		monitor := &script.Monitor{}
		app := core.NewApp(diagnostics(dir, monitor))
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		s := script.New(func(uuid.UUID) bool { return true })
		s.Monitor = monitor
		s.Start(uuid.UUID{1}, "stuck-lever", func(*script.Ctx) { select {} })
		s.Tick(1)
		t.Fatal("returned from a stuck script")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 13*time.Second)
	defer cancel()
	dir := t.TempDir()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRunawayScriptRelease$")
	cmd.Env = append(os.Environ(), key+"="+dir)
	b, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 70 || !strings.Contains(string(b), "stuck-lever") {
		t.Fatalf("watchdog exit %v: %.500s", err, b)
	}
	files, err := filepath.Glob(filepath.Join(dir, "hang-*.txt"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	report, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(report), "stuck-lever") || !strings.Contains(string(report), uuid.UUID{1}.String()) {
		t.Fatalf("missing owner or script name: %v", err)
	}
}
