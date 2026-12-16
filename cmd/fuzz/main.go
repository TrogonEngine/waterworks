// Command fuzz runs every fuzz target of this module, each for a set time.
//
//	go run ./cmd/fuzz [-time 30s] [-run REGEXP] [-list]
//
// It finds the targets in the test files, so a new one needs no entry
// anywhere. A failing input is saved by go test in the package's
// testdata/fuzz directory, and the other targets still run.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, ".", os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fuzz:", err)
		os.Exit(1)
	}
}

type target struct {
	pkg, name string
	tags      string // the first of tagSets that builds it
}

// tagSets are the builds that test files are written for.
var tagSets = []string{"", "dev", "agentapi", "nullbackend"}

func run(ctx context.Context, dir string, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("fuzz", flag.ContinueOnError)
	length := fs.Duration("time", 30*time.Second, "fuzzing time for each target")
	only := fs.String("run", "", "fuzz only the targets whose package.Name matches")
	list := fs.Bool("list", false, "print the targets and exit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *length <= 0 {
		return errors.New("usage: fuzz [-time DURATION] [-run REGEXP] [-list]")
	}
	match, err := regexp.Compile(*only)
	if err != nil {
		return err
	}
	targets, err := discover(ctx, dir)
	if err != nil {
		return err
	}
	targets = slices.DeleteFunc(targets, func(t target) bool { return !match.MatchString(t.pkg + "." + t.name) })
	if len(targets) == 0 {
		return errors.New("no fuzz target matches")
	}
	var failed []string
	for _, t := range targets {
		if *list {
			fmt.Fprintf(out, "%s.%s %s\n", t.pkg, t.name, t.tags)
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		begin := time.Now()
		text, err := fuzz(ctx, dir, t, *length)
		if err != nil {
			failed = append(failed, t.pkg+"."+t.name)
			fmt.Fprintf(out, "FAIL %s.%s: %v\n%s\n", t.pkg, t.name, err, text)
			continue
		}
		fmt.Fprintf(out, "ok   %s.%s in %v, %s\n", t.pkg, t.name, time.Since(begin).Round(time.Second), progress(text))
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d of %d targets failed: %s", len(failed), len(targets), strings.Join(failed, ", "))
	}
	return nil
}

func fuzz(ctx context.Context, dir string, t target, length time.Duration) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", "test", "-tags="+t.tags, "-run=^$", "-fuzz=^"+t.name+"$", "-fuzztime="+length.String(), t.pkg)
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

// progress is the last count go test printed.
func progress(text []byte) string {
	last := "no progress reported"
	for line := range strings.Lines(string(text)) {
		if _, count, ok := strings.Cut(line, "execs: "); ok {
			last = "execs: " + strings.TrimSpace(count)
		}
	}
	return last
}

// discover lists every fuzz target, and fails when a test file holds one
// that no tag set builds: it would silently never run.
func discover(ctx context.Context, dir string) ([]target, error) {
	var targets []target
	seen := map[string]bool{} // files
	for _, tags := range tagSets {
		cmd := exec.CommandContext(ctx, "go", "list", "-tags="+tags, "-json=ImportPath,Dir,TestGoFiles,XTestGoFiles", "./...")
		cmd.Dir = dir
		var problem bytes.Buffer
		cmd.Stderr = &problem
		data, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list -tags=%s: %w\n%s", tags, err, problem.Bytes())
		}
		for dec := json.NewDecoder(bytes.NewReader(data)); ; {
			var p struct {
				ImportPath, Dir           string
				TestGoFiles, XTestGoFiles []string
			}
			if err := dec.Decode(&p); err == io.EOF {
				break
			} else if err != nil {
				return nil, err
			}
			for _, name := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
				path := filepath.Join(p.Dir, name)
				if seen[path] {
					continue
				}
				seen[path] = true
				names, err := targetsIn(path)
				if err != nil {
					return nil, err
				}
				for _, n := range names {
					targets = append(targets, target{p.ImportPath, n, tags})
				}
			}
		}
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// go list leaves these and nested modules out as well.
			name := d.Name()
			_, nested := os.Stat(filepath.Join(path, "go.mod"))
			if path != root && (name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || nested == nil) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") || seen[path] {
			return nil
		}
		names, err := targetsIn(path)
		if err == nil && len(names) > 0 {
			err = fmt.Errorf("%s: no tag set builds %s", path, strings.Join(names, ", "))
		}
		return err
	})
	return targets, err
}

// targetsIn names the functions go test takes as fuzz targets.
func targetsIn(path string) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Fuzz") || fn.Type.Params.NumFields() != 1 {
			continue
		}
		if p, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr); ok {
			if s, ok := p.X.(*ast.SelectorExpr); ok && s.Sel.Name == "F" {
				names = append(names, fn.Name.Name)
			}
		}
	}
	return names, nil
}
