package core

import (
	"time"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// cursorBlinkMs is the half-period of the input cursor blink: visible for this
// long, hidden for this long.
const cursorBlinkMs = 500

// Backspace auto-repeat, in ticks (~60/s): one delete on press, then after a
// hold delay it repeats. ebiten only auto-repeats typed characters, not
// Backspace, so a held Backspace is repeated here by hand.
const (
	backspaceDelay  = 30 // hold this long before auto-repeat starts (~0.5s)
	backspaceRepeat = 3  // then delete once every this many ticks (~20/s)
)

// TextField is the one keyboard-text-entry mechanism shared by every input in
// the game (chat, hero name, world name, server address): it owns the edit rules
// (append typed runes, Backspace deletes a whole rune, an optional rune cap) and
// the blinking cursor. A field is just data -- the owning node decides where and
// with what prompt to draw Render's output.
type TextField struct {
	Text   string
	MaxLen int // cap in runes; 0 = unlimited
}

// Update applies one frame of editing. Call it from the owner's Update only when
// the field has focus (the chat is open, this menu page is active).
func (f *TextField) Update() {
	if backspaceFires(inpututil.KeyPressDuration(ebiten.KeyBackspace)) && f.Text != "" {
		_, size := utf8.DecodeLastRuneInString(f.Text)
		f.Text = f.Text[:len(f.Text)-size]
	}

	for _, r := range ebiten.AppendInputChars(nil) {
		if f.MaxLen > 0 && utf8.RuneCountInString(f.Text) >= f.MaxLen {
			break
		}

		f.Text += string(r)
	}
}

// backspaceFires reports whether a Backspace held for d ticks should delete this
// tick: once on the initial press, then on the repeat cadence after the delay.
func backspaceFires(d int) bool {
	return d == 1 || (d > backspaceDelay && (d-backspaceDelay)%backspaceRepeat == 0)
}

// Render is the field text with a blinking block cursor appended, ready for
// DrawText. The cursor holds its column when blinked off (a space, not nothing)
// so the line width doesn't twitch.
func (f *TextField) Render() string {
	if f.CursorOn() {
		return f.Text + "_"
	}

	return f.Text + " "
}

// CursorOn reports whether the blink cursor is in its visible half this instant,
// for a caller that draws the cursor itself (e.g. layered over completion ghost
// text) instead of using Render's trailing glyph.
func (f *TextField) CursorOn() bool {
	return (time.Now().UnixMilli()/cursorBlinkMs)%2 == 0
}
