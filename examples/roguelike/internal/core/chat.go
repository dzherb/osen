package core

import (
	"hash/fnv"
	"image/color"
	"strings"
	"unicode/utf8"
)

// ChatMaxLen caps a chat line's length (in runes). The client stops accepting
// typed characters here; the server re-clamps incoming text as a trust boundary.
const ChatMaxLen = 100

// ClampChatText trims a chat line to ChatMaxLen runes. Rune-based so a multi-byte
// character can't be split into invalid UTF-8 (which text.Draw would render as
// garbage).
func ClampChatText(s string) string {
	if utf8.RuneCountInString(s) <= ChatMaxLen {
		return s
	}

	r := []rune(s)

	return string(r[:ChatMaxLen])
}

// SameName reports whether two player names refer to the same player: the one
// rule for matching hero names everywhere (/kick's target, the roster, self
// checks). Trimmed and case-insensitive, so " Bob " and "bob" are the same.
func SameName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// namePalette is a set of readable, distinct colours on the dark log
// background. NameColor maps a player name into it, so a player's name is the
// same colour for everyone -- each client derives it locally from the name, so
// no colour crosses the wire.
var namePalette = []color.RGBA{ //nolint:gochecknoglobals
	{R: 235, G: 110, B: 110, A: 255}, // red
	{R: 235, G: 165, B: 90, A: 255},  // orange
	{R: 230, G: 215, B: 95, A: 255},  // yellow
	{R: 130, G: 215, B: 120, A: 255}, // green
	{R: 110, G: 210, B: 200, A: 255}, // teal
	{R: 120, G: 180, B: 245, A: 255}, // blue
	{R: 170, G: 150, B: 245, A: 255}, // purple
	{R: 240, G: 150, B: 215, A: 255}, // pink
}

// NameColor picks a chat-name colour deterministically from the name, so the
// same player reads the same colour across every client and run.
func NameColor(name string) color.RGBA {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))

	return namePalette[h.Sum32()%uint32(len(namePalette))]
}

// InputCaptured reports whether a modal overlay (the chat input, a future
// console) is capturing the keyboard, so gameplay input consumers -- movement,
// attack, camera zoom -- go quiet while it is. Set once by the app to the chat's
// IsOpen; nil means never captured. The pause menu is not wired here: in
// single-player it freezes the scene (input stops anyway), and the co-op client
// gates its own input explicitly.
var InputCaptured func() bool //nolint:gochecknoglobals

// IsInputCaptured is the nil-safe read of InputCaptured.
func IsInputCaptured() bool { return InputCaptured != nil && InputCaptured() }
