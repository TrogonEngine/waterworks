//go:build dev

package main

import (
	"embed"
	"errors"
	"io/fs"
)

// Test-only catalogues for the bidirectional text checks. They translate
// only the book and fall back to English elsewhere.
//
//go:embed testdata/loc/*.json
var testCatalogues embed.FS

type overlay [2]fs.FS

func (o overlay) Open(name string) (fs.File, error) {
	f, err := o[0].Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return o[1].Open(name)
	}
	return f, err
}

// catalogue returns the files and locale for text.Load. -test-locale
// overrides the saved language without changing the preferences.
func (d *development) catalogue(files fs.FS, locale string) (fs.FS, string) {
	if d.testLocale == "" {
		return files, locale
	}
	sub, err := fs.Sub(testCatalogues, "testdata/loc")
	if err != nil {
		panic(err)
	}
	return overlay{sub, files}, d.testLocale
}
