package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// blockSize is how much of the pak one range request fetches.
const blockSize = 64 << 10

//go:embed page
var page embed.FS

// asset is a file whose name holds its hash, so a browser keeps it for
// good and a new build never meets an old part.
type asset struct {
	Name string `json:"name"`
	Size int    `json:"size"`
}

// site is the build as the page gets it.
type site struct {
	Wasm asset `json:"wasm"`
	Pak  asset `json:"pak"`
	Exec asset `json:"-"`
	Page asset `json:"-"`
	// Block is the pak's block size, and Blocks each block's SHA-256.
	Block  int      `json:"block"`
	Blocks []string `json:"blocks"`

	compressed int // the gzip bytes of Wasm
}

// build compiles the game from the checkout at root and writes the site
// into dir.
func build(ctx context.Context, root, dir, tags string) (site, error) {
	s := site{Block: blockSize}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return s, err
	}
	wasm, err := compile(ctx, root, tags)
	if err != nil {
		return s, err
	}
	if s.Wasm, s.compressed, err = add(dir, "game.wasm", wasm, true); err != nil {
		return s, err
	}
	pak, err := os.ReadFile(filepath.Join(root, "game", "content", "waterworks.pak"))
	if err != nil {
		return s, err
	}
	// The pak's entries are compressed already, and a range counts stored
	// bytes.
	if s.Pak, _, err = add(dir, "waterworks.pak", pak, false); err != nil {
		return s, err
	}
	for b := range slices.Chunk(pak, blockSize) {
		sum := sha256.Sum256(b)
		s.Blocks = append(s.Blocks, hex.EncodeToString(sum[:]))
	}
	// The glue has to be the compiler's own.
	goroot, err := golang(ctx, root, "env", "GOROOT")
	if err != nil {
		return s, err
	}
	exec, err := os.ReadFile(filepath.Join(strings.TrimSpace(goroot), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return s, err
	}
	if s.Exec, _, err = add(dir, "wasm_exec.js", exec, true); err != nil {
		return s, err
	}
	js, err := page.ReadFile("page/page.js")
	if err != nil {
		return s, err
	}
	if s.Page, _, err = add(dir, "page.js", js, true); err != nil {
		return s, err
	}
	t, err := template.ParseFS(page, "page/index.html")
	if err != nil {
		return s, err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, s); err != nil {
		return s, err
	}
	return s, os.WriteFile(filepath.Join(dir, "index.html"), b.Bytes(), 0o644)
}

// add writes data under its hashed name, and its gzip encoding beside it
// when compress is set. The second result is the encoding's size.
func add(dir, name string, data []byte, compress bool) (asset, int, error) {
	sum := sha256.Sum256(data)
	ext := filepath.Ext(name)
	a := asset{Name: fmt.Sprintf("%s.%x%s", strings.TrimSuffix(name, ext), sum[:8], ext), Size: len(data)}
	path := filepath.Join(dir, a.Name)
	if err := os.WriteFile(path, data, 0o644); err != nil || !compress {
		return a, 0, err
	}
	var b bytes.Buffer
	z, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err != nil {
		return a, 0, err
	}
	if _, err := z.Write(data); err != nil {
		return a, 0, err
	}
	if err := z.Close(); err != nil {
		return a, 0, err
	}
	return a, b.Len(), os.WriteFile(path+".gz", b.Bytes(), 0o644)
}

func compile(ctx context.Context, root, tags string) ([]byte, error) {
	tmp, err := os.MkdirTemp("", "waterworks-wasm-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "game.wasm")
	if _, err := golang(ctx, root, "build", "-trimpath", "-ldflags=-s -w", "-tags="+tags, "-o", out, "./cmd/game"); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

func golang(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %w\n%s", args[0], err, stderr.Bytes())
	}
	return string(b), nil
}

// handler serves a built site: hashed files for good, the page anew each
// time, and the gzip encoding when there is one.
func handler(dir string) http.Handler {
	types := map[string]string{
		".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8",
		".wasm": "application/wasm", ".pak": "application/octet-stream",
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		kind, ok := types[filepath.Ext(name)]
		if !ok || name != filepath.Base(name) {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("Content-Type", kind)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		if name == "index.html" {
			h.Set("Cache-Control", "no-cache")
		}
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path + ".gz"); err == nil {
			h.Set("Vary", "Accept-Encoding")
			if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				h.Set("Content-Encoding", "gzip")
				path += ".gz"
			}
		}
		f, err := os.Open(path)
		if err != nil {
			h.Del("Cache-Control")
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			http.Error(w, "stat failed", http.StatusInternalServerError)
			return
		}
		http.ServeContent(w, r, name, info.ModTime(), f)
	})
}
