package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	dir := t.TempDir()
	wasm := bytes.Repeat([]byte("\x00asm waterworks "), 1000)
	w, small, err := add(dir, "game.wasm", wasm, true)
	if err != nil {
		t.Fatal(err)
	}
	if small == 0 || small >= len(wasm) || w.Size != len(wasm) || !strings.HasPrefix(w.Name, "game.") || !strings.HasSuffix(w.Name, ".wasm") {
		t.Fatal(w, small)
	}
	pak := []byte("0123456789")
	p, _, err := add(dir, "waterworks.pak", pak, false)
	if err != nil {
		t.Fatal(err)
	}
	h := handler(dir)
	get := func(path string, headers ...string) *http.Response {
		r := httptest.NewRequest("GET", path, nil)
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Result()
	}

	r := get("/"+w.Name, "Accept-Encoding", "gzip, br")
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "application/wasm" || r.Header.Get("Content-Encoding") != "gzip" ||
		!strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
		t.Fatal(r.Status, r.Header)
	}
	z, err := gzip.NewReader(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(z); err != nil || !bytes.Equal(b, wasm) {
		t.Fatal("wrong bytes", err)
	}
	if r := get("/" + w.Name); r.Header.Get("Content-Encoding") != "" {
		t.Fatal("gzip for a client that takes none")
	}

	r = get("/"+p.Name, "Range", "bytes=2-4", "Accept-Encoding", "gzip")
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != http.StatusPartialContent || string(b) != "234" || r.Header.Get("Content-Encoding") != "" {
		t.Fatal(r.Status, r.Header, string(b))
	}
	for _, path := range []string{"/none", "/" + w.Name + ".gz", "/../site.go", "/game.wasm", "/x/" + w.Name} {
		if r := get(path); r.StatusCode != http.StatusNotFound {
			t.Error(path, r.Status)
		}
	}
}
