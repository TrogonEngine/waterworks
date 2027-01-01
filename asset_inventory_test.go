package waterworks_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/text/fonts"
)

// Inspect the bytes the game links, even when the engine comes from the
// module cache. Its fonts/OFL.txt carries the copyright notices.
func TestAssetInventory(t *testing.T) {
	const prefix = "github.com/trogonengine/trogon/text/fonts/"
	err := checkInventory(os.DirFS("assets"), map[string][]byte{
		prefix + "Inter-Regular.ttf":      fonts.InterRegular,
		prefix + "Inter-Bold.ttf":         fonts.InterBold,
		prefix + "NotoSansArabic.ttf":     fonts.NotoSansArabic,
		prefix + "NotoSansHebrew.ttf":     fonts.NotoSansHebrew,
		prefix + "NotoSansDevanagari.ttf": fonts.NotoSansDevanagari,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func checkInventory(root fs.FS, embedded map[string][]byte) error {
	const name = "LICENCES.json"
	data, err := fs.ReadFile(root, name)
	if err != nil {
		return err
	}
	var manifest struct {
		Original   []string
		ThirdParty []struct{ Path, Source, Author, Licence, SHA256 string } `json:"third_party"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&manifest); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("trailing data in %s", name)
	}

	files := make(map[string]bool)
	if err := fs.WalkDir(root, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported asset %q", path)
		}
		if path != name && !strings.HasSuffix(path, ".go") {
			files[path] = true
		}
		return nil
	}); err != nil {
		return err
	}
	for _, path := range manifest.Original {
		if !files[path] {
			return fmt.Errorf("missing or duplicate original %q", path)
		}
		delete(files, path)
	}
	for path := range embedded {
		if files[path] {
			return fmt.Errorf("ambiguous asset %q", path)
		}
		files[path] = true
	}
	for _, entry := range manifest.ThirdParty {
		path := entry.Path
		if !files[path] {
			return fmt.Errorf("missing or duplicate third-party asset %q", path)
		}
		if strings.TrimSpace(entry.Source) == "" || strings.TrimSpace(entry.Author) == "" ||
			(entry.Licence != "OFL-1.1" && entry.Licence != "CC0-1.0") {
			return fmt.Errorf("check source, author and licence for %q", path)
		}
		contents, ok := embedded[path]
		if !ok {
			contents, err = fs.ReadFile(root, path)
			if err != nil {
				return err
			}
		}
		if fmt.Sprintf("%x", sha256.Sum256(contents)) != entry.SHA256 {
			return fmt.Errorf("SHA-256 mismatch for %q", path)
		}
		delete(files, path)
	}
	for path := range files {
		return fmt.Errorf("unlisted asset %q in %s", path, name)
	}
	return nil
}

func TestInventoryRejectsUntrackedAssets(t *testing.T) {
	for _, tc := range []struct{ manifest, want string }{
		{`{}`, "unlisted"},
		{`{"original":["file","file"]}`, "duplicate"},
		{`{"original":["../file"]}`, "missing"},
		{`{"third_party":[{"path":"file"}]}`, "licence"},
		{`{"third_party":[{"path":"file","author":"artist","source":"studio","licence":"CC0-1.0","sha256":"abcd"}]}`, "SHA-256"},
	} {
		root := fstest.MapFS{"LICENCES.json": {Data: []byte(tc.manifest)}, "file": {Data: []byte("music")}}
		if err := checkInventory(root, nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("manifest %s: got %v, want %s", tc.manifest, err, tc.want)
		}
	}
}
