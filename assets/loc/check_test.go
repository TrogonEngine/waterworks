package loc_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/trogon/text/fonts"
	"github.com/trogonengine/waterworks/assets/loc"
	"golang.org/x/image/font/sfnt"
)

func chain(t testing.TB) func(rune) bool {
	t.Helper()
	var parsed []*sfnt.Font
	for _, data := range [][]byte{fonts.InterRegular, fonts.InterBold, fonts.NotoSansArabic, fonts.NotoSansHebrew, fonts.NotoSansDevanagari} {
		f, err := sfnt.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, f)
	}
	return func(r rune) bool {
		var buf sfnt.Buffer
		for _, f := range parsed {
			if i, err := f.GlyphIndex(&buf, r); err == nil && i != 0 {
				return true
			}
		}
		return false
	}
}

// Every key translated, with its placeholders and plural forms, in
// characters the shipped fonts have.
func TestCataloguesComplete(t *testing.T) {
	if err := loc.Check(loc.Files, chain(t)); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFindsProblems(t *testing.T) {
	en := `{"a":"Hi {name}","b":"B","n":{"one":"{count} x","other":"{count} xs"}}`
	for name, tc := range map[string]struct{ file, body, want string }{
		"missing key":  {"pt-BR.json", `{"a":"Oi {name}","n":{"one":"{count} x","other":"{count} x"}}`, `"b": missing`},
		"extra key":    {"pt-BR.json", `{"a":"Oi {name}","b":"B","c":"C","n":{"one":"{count} x","other":"{count} x"}}`, `"c": not in en.json`},
		"placeholder":  {"pt-BR.json", `{"a":"Oi {nome}","b":"B","n":{"one":"{count} x","other":"{count} x"}}`, `placeholders [{nome}]`},
		"plural form":  {"pl.json", `{"a":"Hej {name}","b":"B","n":{"one":"{count} x","other":"{count} x"}}`, `no "few" form`},
		"font":         {"ja.json", `{"a":"水 {name}","b":"B","n":{"other":"{count} x"}}`, `no font draws`},
		"not a locale": {"zz-!.json", `{}`, `zz-!.json`},
	} {
		err := loc.Check(fstest.MapFS{"en.json": {Data: []byte(en)}, tc.file: {Data: []byte(tc.body)}}, chain(t))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %s", name, err, tc.want)
		}
	}
}

func FuzzLoc(f *testing.F) {
	for _, name := range []string{"en.json", "pt-BR.json"} {
		data, err := loc.Files.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data, "hud.pumps", 2)
	}
	f.Add([]byte(`{"a":{"other":"{"}}`), "a", -1)
	f.Add([]byte(`{"a":null}`), "a", 0)
	f.Fuzz(func(t *testing.T, data []byte, key string, n int) {
		c, err := text.Load(fstest.MapFS{"en.json": {Data: data}}, "en", false, nil)
		if err != nil {
			return
		}
		if len(c.Format(key, n, map[string]string{"key": "E"})) > 1<<24 {
			t.Fatal("text grew without bound")
		}
	})
}
