package i18n

import (
	"testing"
	"testing/fstest"
)

//nolint:paralleltest // mutates package-level dicts/sources
func TestLoadMods(t *testing.T) {
	mods := fstest.MapFS{
		"locales/fr.json":     {Data: []byte(`{"menu.play":"Jouer"}`)}, // new language
		"locales/en.json":     {Data: []byte(`{"menu.play":"Start"}`)}, // override built-in
		"locales/broken.json": {Data: []byte(`not json`)},              // skipped, not fatal
	}

	Load(mods)
	t.Cleanup(func() { sources = locales; dicts = loadDicts(true) }) // restore for other tests

	SetLang("fr")

	if got := T("menu.play"); got != "Jouer" {
		t.Fatalf("custom lang fr menu.play = %q", got)
	}

	SetLang("en")

	if got := T("menu.play"); got != "Start" {
		t.Fatalf("mod override en menu.play = %q, want Start", got)
	}

	// ru came only from the embedded base and survives the overlay.
	SetLang("ru")

	if got := T("menu.play"); got != "Играть" {
		t.Fatalf("base ru menu.play = %q after Load", got)
	}

	SetLang("en")
}

func TestT(t *testing.T) {
	t.Parallel()

	SetLang("en")

	if got := T("menu.play"); got != "Play" {
		t.Fatalf("en menu.play = %q", got)
	}

	SetLang("ru")

	if got := T("menu.play"); got != "Играть" {
		t.Fatalf("ru menu.play = %q", got)
	}

	// missing key -> returns the key, never crashes
	if got := T("nope.nope"); got != "nope.nope" {
		t.Fatalf("missing key = %q", got)
	}

	// unknown lang is ignored (stays on ru)
	SetLang("xx")

	if Lang() != "ru" {
		t.Fatalf("unknown lang changed current to %q", Lang())
	}

	// Tf formats the translated value
	SetLang("en")

	if got := Tf("menu.world_hint", "forest"); got != "Enter to start (forest), Esc to cancel" {
		t.Fatalf("Tf = %q", got)
	}

	// NextLang cycles and wraps
	SetLang("en")

	if got := NextLang(); got != "ru" {
		t.Fatalf("NextLang from en = %q", got)
	}

	SetLang("ru")

	if got := NextLang(); got != "en" {
		t.Fatalf("NextLang from ru = %q", got)
	}

	SetLang("en")
}
