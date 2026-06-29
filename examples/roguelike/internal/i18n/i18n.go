// Package i18n is the single choke point for user-facing strings.
//
// Rule: never write a literal the player can read. Call T("key") (or Tf for
// formatted strings) instead. Translations live in locales/*.json — adding a
// language is adding a file, no Go changes. Everything behind T is swappable;
// the call sites are not, so route through it from day one.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

//go:embed locales/*.json
var locales embed.FS

const fallback = "en"

var current = fallback //nolint:gochecknoglobals

var dicts = loadDicts() //nolint:gochecknoglobals

// loadDicts reads every locales/*.json into a lang -> key -> text map. Embedded
// data is a build asset, so a missing dir or malformed file is a panic, not a
// recoverable error.
func loadDicts() map[string]map[string]string {
	out := map[string]map[string]string{}

	files, err := locales.ReadDir("locales")
	if err != nil {
		panic(err)
	}

	for _, f := range files {
		data, err := locales.ReadFile("locales/" + f.Name())
		if err != nil {
			panic(err)
		}

		d := map[string]string{}
		if err := json.Unmarshal(data, &d); err != nil {
			panic(fmt.Sprintf("i18n: %s: %v", f.Name(), err))
		}

		out[strings.TrimSuffix(f.Name(), ".json")] = d
	}

	return out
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
