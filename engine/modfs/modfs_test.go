package modfs

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestOverlay(t *testing.T) {
	t.Parallel()

	base := fstest.MapFS{
		"locales/en.json": {Data: []byte("base-en")},
		"locales/ru.json": {Data: []byte("base-ru")},
	}
	mod := fstest.MapFS{
		"locales/en.json": {Data: []byte("mod-en")}, // shadows base
		"locales/fr.json": {Data: []byte("mod-fr")}, // new file
	}
	o := OverlayFS{base, mod}

	// Open: higher layer wins for a shared path, lower layer still reachable.
	if got := read(t, o, "locales/en.json"); got != "mod-en" {
		t.Fatalf("en = %q, want mod-en (higher layer)", got)
	}

	if got := read(t, o, "locales/ru.json"); got != "base-ru" {
		t.Fatalf("ru = %q, want base-ru (only in base)", got)
	}

	if got := read(t, o, "locales/fr.json"); got != "mod-fr" {
		t.Fatalf("fr = %q, want mod-fr (only in mod)", got)
	}

	// ReadDir: union across layers, each name once, sorted.
	entries, err := o.ReadDir("locales")
	if err != nil {
		t.Fatal(err)
	}

	got := names(entries)
	want := []string{"en.json", "fr.json", "ru.json"}

	if len(got) != len(want) {
		t.Fatalf("readdir = %v, want %v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("readdir = %v, want %v", got, want)
		}
	}

	// Missing path in every layer -> ErrNotExist, not a panic.
	if _, err := o.Open("nope"); err == nil {
		t.Fatal("expected error opening missing file")
	}

	if _, err := o.ReadDir("nope"); err == nil {
		t.Fatal("expected error reading missing dir")
	}
}

func read(t *testing.T, o OverlayFS, name string) string {
	t.Helper()

	data, err := fs.ReadFile(o, name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}

	return string(data)
}

func names(entries []fs.DirEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}

	return out
}
