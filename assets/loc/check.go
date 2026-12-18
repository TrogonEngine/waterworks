package loc

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

var placeholder = regexp.MustCompile(`\{[^{}]*\}`)

// Check compares every catalogue in files with en.json: the same keys,
// the same placeholders, the plural forms its language needs, and only
// characters the fonts can draw. It reports every problem, not the first.
func Check(files fs.FS, covered func(rune) bool) error {
	names, err := fs.Glob(files, "*.json")
	if err != nil {
		return err
	}
	base, err := messages(files, "en.json")
	if err != nil {
		return err
	}
	var problems []error
	bad := func(name, key, format string, args ...any) {
		problems = append(problems, fmt.Errorf("%s %q: %s", name, key, fmt.Sprintf(format, args...)))
	}
	for _, name := range names {
		got, err := messages(files, name)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		tag, err := language.Parse(strings.TrimSuffix(name, ".json"))
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", name, err))
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(base)) {
			if got[key] == nil {
				bad(name, key, "missing")
			}
		}
		for _, key := range slices.Sorted(maps.Keys(got)) {
			forms := got[key]
			if base[key] == nil {
				bad(name, key, "not in en.json")
				continue
			}
			want := placeholders(base[key]["other"])
			for _, form := range slices.Sorted(maps.Keys(forms)) {
				if have := placeholders(forms[form]); !slices.Equal(have, want) {
					bad(name, key, "%s has placeholders %v, en has %v", form, have, want)
				}
				for _, r := range forms[form] {
					if !unicode.IsControl(r) && !covered(r) {
						bad(name, key, "no font draws %q (%U)", r, r)
					}
				}
			}
			if len(base[key]) > 1 {
				for _, form := range pluralForms(tag) {
					if forms[form] == "" {
						bad(name, key, "no %q form", form)
					}
				}
			}
		}
	}
	return errors.Join(problems...)
}

func messages(files fs.FS, name string) (map[string]map[string]string, error) {
	data, err := fs.ReadFile(files, name)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	out := make(map[string]map[string]string, len(raw))
	for key, b := range raw {
		var one string
		forms := map[string]string{}
		if json.Unmarshal(b, &one) == nil {
			forms["other"] = one
		} else if err := json.Unmarshal(b, &forms); err != nil {
			return nil, fmt.Errorf("%s %q: %w", name, key, err)
		}
		out[key] = forms
	}
	return out, nil
}

func placeholders(s string) []string {
	found := placeholder.FindAllString(s, -1)
	slices.Sort(found)
	return found
}

// pluralForms lists the forms a language uses for whole numbers up to 200.
func pluralForms(tag language.Tag) []string {
	names := map[plural.Form]string{plural.Other: "other", plural.Zero: "zero", plural.One: "one", plural.Two: "two", plural.Few: "few", plural.Many: "many"}
	used := map[string]bool{}
	for n := range 201 {
		digits := []byte(fmt.Sprint(n))
		for i := range digits {
			digits[i] -= '0'
		}
		used[names[plural.Cardinal.MatchDigits(tag, digits, len(digits), 0)]] = true
	}
	return slices.Sorted(maps.Keys(used))
}
