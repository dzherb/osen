package i18n

import "testing"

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
