// Package i18n is the single choke point for user-facing strings.
//
// Rule: never write a literal the player can read. Call T("key") (or Tf for
// formatted strings) instead. Translations live in locales/*.json — adding a
// language is adding a file, no Go changes. Everything behind T is swappable;
// the call sites are not, so route through it from day one.
//
// Locales load from the embedded set at startup; Load layers a mods directory
// on top so players can drop in custom languages — see Load.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"sort"
	"strings"

	"osen/engine/modfs"
)

//go:embed locales/*.json
var locales embed.FS

const fallback = "en"

var current = fallback //nolint:gochecknoglobals

// sources is where loadDicts reads locales/*.json from — the embed alone until
// Load layers a mods dir over it.
var sources fs.FS = locales //nolint:gochecknoglobals

var dicts = loadDicts(true) //nolint:gochecknoglobals

// Load layers a mods filesystem over the embedded locales and reloads. Files
// under <mods>/locales/*.json add new languages or replace built-in ones
// whole-file (not per-key, so ship a complete file). Bad mod files are logged
// and skipped, never fatal. Call once at startup, before the first T().
func Load(mods fs.FS) {
	sources = modfs.OverlayFS{locales, mods}
	dicts = loadDicts(false)
}

// loadDicts reads every locales/*.json from sources into a lang -> key -> text
// map. strict is for the embedded base (a build asset: a missing dir or bad
// file is a panic); Load passes strict=false for the untrusted mods layer,
// where a bad file is logged and skipped.
func loadDicts(strict bool) map[string]map[string]string {
	out := map[string]map[string]string{}

	files, err := fs.ReadDir(sources, "locales")
	if err != nil {
		if strict {
			panic(err)
		}

		log.Printf("i18n: %v", err)

		return out
	}

	for _, f := range files {
		name := "locales/" + f.Name()

		data, err := fs.ReadFile(sources, name)
		if err != nil {
			fail(strict, name, err)

			continue
		}

		d := map[string]string{}
		if err := json.Unmarshal(data, &d); err != nil {
			fail(strict, name, err)

			continue
		}

		out[strings.TrimSuffix(f.Name(), ".json")] = d
	}

	return out
}

func fail(strict bool, name string, err error) {
	if strict {
		panic(fmt.Sprintf("i18n: %s: %v", name, err))
	}

	log.Printf("i18n: skip %s: %v", name, err)
}

// SetLang switches the active language. Unknown langs are ignored (stays put).
func SetLang(lang string) {
	if _, ok := dicts[lang]; ok {
		current = lang
	}
}

// Lang reports the active language code.
func Lang() string { return current }

// Langs lists available language codes, sorted (so a UI cycle is stable).
func Langs() []string {
	out := make([]string, 0, len(dicts))

	for l := range dicts {
		out = append(out, l)
	}

	sort.Strings(out)

	return out
}

// NextLang returns the language after the active one in Langs order, wrapping.
// Drives a single "cycle language" UI control.
func NextLang() string {
	langs := Langs()

	for i, l := range langs {
		if l == current {
			return langs[(i+1)%len(langs)]
		}
	}

	return current
}

// T looks up key in the active language, falls back to English, then to the
// key itself (so a missing translation is visible, never a crash).
func T(key string) string {
	if s, ok := dicts[current][key]; ok {
		return s
	}

	if s, ok := dicts[fallback][key]; ok {
		return s
	}

	return key
}

// Tf is T plus fmt.Sprintf — the translated value is the format string.
func Tf(key string, args ...any) string {
	return fmt.Sprintf(T(key), args...)
}
