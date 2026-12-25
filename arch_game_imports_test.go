package waterworks_test

// The import allowlist of game/ (docs/blueprint/10-agent-api.md, "Agent-written
// code"; roadmap M5.5). Gameplay code is what agents write most, and a few
// standard-library packages reach past every sandbox the engine offers:
// starting processes, the network, raw system calls, native code and
// unchecked memory. Every import of every Go file under game/, test files
// and files behind build constraints included, must be one of:
//
//   - a standard-library package that is not on gameDeniedStdlib;
//   - a package of this module;
//   - a package of a module on gameModules (some only from test files);
//   - an entry of gameImportExceptions, which names one file and one import
//     and says why.
//
// The lint stops accidents by cooperative agents. It is not a security
// boundary: os.StartProcess, go:linkname, assembly and generated code all
// get around an import list. This file is a guard file: agents cannot change
// it (trogon/docs/agent-guards.md).

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gameDeniedStdlib names the standard-library packages game/ may not import,
// with the reason. An entry covers its subpackages (net covers net/http).
var gameDeniedStdlib = map[string]string{
	"os/exec":       "starts processes",
	"net":           "opens network connections",
	"crypto/tls":    "dials network connections (tls.Dial)",
	"log/syslog":    "dials the system logger",
	"unsafe":        "bypasses memory safety",
	"syscall":       "makes raw system calls",
	"plugin":        "loads native code at run time",
	"runtime/cgo":   "is the cgo runtime",
	"runtime/debug": "changes process-wide memory, GC and thread limits",
	"reflect":       "reaches unexported state; game code reads components through typed accessors",
	"debug":         "reads binaries and their debug information",
	cgoPseudoPkg:    "calls C; the module builds with CGO_ENABLED=0",
}

// gameModule is a module outside this one that game/ may import.
type gameModule struct {
	why      string
	testOnly bool // only _test.go files may import it
}

// gameModules lists the modules game/ may import, taken from what it imports
// today. A module covers all of its packages.
var gameModules = map[string]gameModule{
	"github.com/go-gl/mathgl":                   {why: "vector math, the type contracts/ use"},
	"github.com/trogonengine/trogon/core":       {why: "Tier 0 and the contracts: App, world, scripts, components"},
	"github.com/trogonengine/trogon/animation":  {why: "animation playback the characters drive"},
	"github.com/trogonengine/trogon/physics":    {why: "the physics simulation gameplay queries"},
	"github.com/trogonengine/trogon/navigation": {why: "path finding for characters"},
	"github.com/trogonengine/trogon/assets":     {why: "the bake library, for the bake tools under game/internal"},
	"github.com/trogonengine/trogon/editor":     {why: "editor documents, merge and null UI, to test rooms and the UI", testOnly: true},
	"github.com/trogonengine/trogon/mixer":      {why: "offline mixing and null output in sound tests", testOnly: true},
	"github.com/trogonengine/trogon/text":       {why: "localized UI and input tests", testOnly: true},
}

// gameImportException lets one file import one package the rules deny.
type gameImportException struct {
	file string // slash-separated, relative to the module root
	imp  string
}

// gameImportExceptions names the files that may import a denied package,
// with the reason. Each entry must still be needed.
var gameImportExceptions = map[gameImportException]string{
	{"game/components/components_test.go", "os/exec"}: "runs `go list` to find core's directory for the schema-lock check",
	{"game/autopilot/scenario_test.go", "reflect"}:    "reflect.DeepEqual compares a scenario before and after a round trip",
}

// gameFile is one Go file under game/ and its imports.
type gameFile struct {
	rel     string // slash-separated, relative to the module root
	test    bool   // a _test.go file
	imports []string
}

func TestGameImportAllowlist(t *testing.T) {
	files := loadGameFiles(t)

	// Sanity check: the loader must see production, test and
	// build-constrained files, or the rule would pass vacuously.
	for _, want := range []string{
		"game/session/session.go",            // a production file
		"game/components/components_test.go", // a test file
		"game/session/replay.go",             // a file behind a build tag
	} {
		if !slices.ContainsFunc(files, func(f gameFile) bool { return f.rel == want }) {
			t.Fatalf("file %s not found by the loader; found %d files", want, len(files))
		}
	}

	for _, v := range checkGameImports(files) {
		t.Error(v)
	}
	for _, v := range checkGameAllowlist(files) {
		t.Error(v)
	}
}

// TestGameImportRulesCatchViolations proves the allowlist rejects each kind
// of disallowed import, from synthetic files and from a parsed source file.
func TestGameImportRulesCatchViolations(t *testing.T) {
	tests := []struct {
		name string
		file gameFile
		want string // substring of the single violation; "" for none
	}{
		{"standard library", gameFile{rel: "game/x/x.go", imports: []string{"fmt", "math", "encoding/json", "os"}}, ""},
		{"own module", gameFile{rel: "game/x/x.go", imports: []string{modulePath + "/game/session"}}, ""},
		{"engine module", gameFile{rel: "game/x/x.go", imports: []string{"github.com/trogonengine/trogon/core/contracts/world"}}, ""},
		{"test-only module from a test", gameFile{rel: "game/x/x_test.go", test: true, imports: []string{"github.com/trogonengine/trogon/editor/merge"}}, ""},
		{"os/exec", gameFile{rel: "game/x/x.go", imports: []string{"os/exec"}}, `"os/exec": starts processes`},
		{"net subpackage", gameFile{rel: "game/x/x.go", imports: []string{"net/http"}}, `"net/http": opens network connections`},
		{"unsafe", gameFile{rel: "game/x/x.go", imports: []string{"unsafe"}}, "bypasses memory safety"},
		{"syscall/js", gameFile{rel: "game/x/x.go", imports: []string{"syscall/js"}}, "raw system calls"},
		{"debug/elf", gameFile{rel: "game/x/x.go", imports: []string{"debug/elf"}}, "debug information"},
		{"reflect in a test", gameFile{rel: "game/x/x_test.go", test: true, imports: []string{"reflect"}}, `"reflect"`},
		{"cgo", gameFile{rel: "game/x/x.go", imports: []string{"C"}}, "CGO_ENABLED=0"},
		{"denied match is by path element", gameFile{rel: "game/x/x.go", imports: []string{"network/x"}}, ""},
		{"test-only module from production", gameFile{rel: "game/x/x.go", imports: []string{"github.com/trogonengine/trogon/text"}},
			"only test files may import github.com/trogonengine/trogon/text"},
		{"unlisted module", gameFile{rel: "game/x/x.go", imports: []string{"github.com/trogonengine/gpu"}}, "not on the game/ import allowlist"},
		{"module prefix is not a module", gameFile{rel: "game/x/x.go", imports: []string{"github.com/trogonengine/corex"}}, "not on the game/ import allowlist"},
		{"exception for its file", gameFile{rel: "game/components/components_test.go", test: true, imports: []string{"os/exec"}}, ""},
		{"exception is per file", gameFile{rel: "game/components/other_test.go", test: true, imports: []string{"os/exec"}}, `"os/exec"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := checkGameImports([]gameFile{tt.file})
			switch {
			case tt.want == "" && len(got) != 0:
				t.Errorf("unexpected violations: %q", got)
			case tt.want != "" && (len(got) != 1 || !strings.Contains(got[0], tt.want)):
				t.Errorf("violations = %q, want one containing %q", got, tt.want)
			}
		})
	}

	// A real file, parsed the way the loader parses one: an agent's gameplay
	// package that shells out and opens a socket is reported twice.
	t.Run("parsed file", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "door.go")
		src := "package door\n\nimport (\n\t\"fmt\"\n\t\"net\"\n\t\"os/exec\"\n)\n\n" +
			"var _ = fmt.Sprint\nvar _ = net.Dial\nvar _ = exec.Command\n"
		if err := os.WriteFile(name, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		imps, _, err := scanFile(name)
		if err != nil {
			t.Fatal(err)
		}
		got := checkGameImports([]gameFile{{rel: "game/door/door.go", imports: imps}})
		if len(got) != 2 || !strings.Contains(got[0], `"net"`) || !strings.Contains(got[1], `"os/exec"`) {
			t.Errorf("violations = %q, want net and os/exec", got)
		}
	})
}

// TestGameAllowlistCatchesStaleEntries proves an exception that no longer
// matches an import, or has no reason, is reported.
func TestGameAllowlistCatchesStaleEntries(t *testing.T) {
	saved := maps.Clone(gameImportExceptions)
	t.Cleanup(func() { gameImportExceptions = saved })
	gameImportExceptions = map[gameImportException]string{
		{"game/x/x_test.go", "reflect"}:    "",
		{"game/x/gone_test.go", "os/exec"}: "removed file",
	}
	files := []gameFile{{rel: "game/x/x_test.go", test: true, imports: []string{"reflect"}}}
	got := checkGameAllowlist(files)
	slices.Sort(got)
	want := []string{
		`gameImportExceptions: game/x/gone_test.go does not import "os/exec"; remove the entry`,
		`gameImportExceptions: game/x/x_test.go importing "reflect" has no reason`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("violations = %q, want %q", got, want)
	}
}

// checkGameImports returns one message per import that the allowlist does
// not allow.
func checkGameImports(files []gameFile) []string {
	var out []string
	for _, f := range files {
		for _, imp := range f.imports {
			if why := gameImportDenied(f, imp); why != "" {
				out = append(out, f.rel+": imports "+`"`+imp+`"`+": "+why)
			}
		}
	}
	return out
}

// gameImportDenied returns why file f may not import imp, or "" if it may.
func gameImportDenied(f gameFile, imp string) string {
	if _, ok := gameImportExceptions[gameImportException{f.rel, imp}]; ok {
		return ""
	}
	for denied, why := range gameDeniedStdlib {
		if under(imp, denied) {
			return why + "; game/ may not import it (exceptions go in gameImportExceptions with a reason)"
		}
	}
	if isStdlib(imp) || under(imp, modulePath) {
		return ""
	}
	for path, m := range gameModules {
		if !under(imp, path) {
			continue
		}
		if m.testOnly && !f.test {
			return "only test files may import " + path
		}
		return ""
	}
	return "not on the game/ import allowlist (gameModules in arch_game_imports_test.go)"
}

// checkGameAllowlist keeps the lists exact: every exception gives a reason
// and is still used, and every module has a reason.
func checkGameAllowlist(files []gameFile) []string {
	var out []string
	for e, why := range gameImportExceptions {
		if why == "" {
			out = append(out, "gameImportExceptions: "+e.file+` importing "`+e.imp+`" has no reason`)
		}
		if !slices.ContainsFunc(files, func(f gameFile) bool { return f.rel == e.file && slices.Contains(f.imports, e.imp) }) {
			out = append(out, "gameImportExceptions: "+e.file+` does not import "`+e.imp+`"; remove the entry`)
		}
	}
	for path, m := range gameModules {
		if m.why == "" {
			out = append(out, "gameModules: "+path+" has no reason")
		}
	}
	return out
}

// loadGameFiles lists every package under game/ with `go list` and parses
// each of its Go files, those excluded by build constraints included.
func loadGameFiles(t *testing.T) []gameFile {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("go command not found: %v", err)
	}
	cmd := exec.Command(goTool, "list", "-e",
		"-json=ImportPath,Dir,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles,IgnoredGoFiles,Error", "./game/...")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.Bytes())
	}

	var files []gameFile
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var lp listedPackage
		if err := dec.Decode(&lp); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("decoding go list output: %v", err)
		}
		if lp.Error != nil && len(lp.IgnoredGoFiles) == 0 {
			t.Fatalf("go list: package %s: %s", lp.ImportPath, lp.Error.Err)
		}
		for _, name := range slices.Concat(lp.GoFiles, lp.CgoFiles, lp.TestGoFiles, lp.XTestGoFiles, lp.IgnoredGoFiles) {
			path := filepath.Join(lp.Dir, name)
			imps, _, err := scanFile(path)
			if err != nil {
				t.Fatalf("parsing %s: %v", path, err)
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, gameFile{
				rel:     filepath.ToSlash(rel),
				test:    strings.HasSuffix(name, "_test.go"),
				imports: imps,
			})
		}
	}
	return files
}
