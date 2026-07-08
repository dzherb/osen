package core

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestSameName(t *testing.T) {
	t.Parallel()

	assert.True(t, SameName("Bob", "bob"), "case-insensitive")
	assert.True(t, SameName(" Bob ", "bob"), "trims both sides")
	assert.False(t, SameName("Bob", "Bobby"), "different names")
	assert.False(t, SameName("", "bob"))
}

func TestClampChatText(t *testing.T) {
	t.Parallel()

	short := "gg wp"
	assert.Equal(t, short, ClampChatText(short)) // under the cap: unchanged

	// Over the cap is trimmed to ChatMaxLen runes, and the result stays valid
	// UTF-8 (multibyte runes aren't split mid-byte).
	long := strings.Repeat("あ", ChatMaxLen+50)
	got := ClampChatText(long)
	assert.Equal(t, ChatMaxLen, utf8.RuneCountInString(got))
	assert.True(t, utf8.ValidString(got))
}

func TestBackspaceFires(t *testing.T) {
	t.Parallel()

	assert.False(t, backspaceFires(0)) // not held
	assert.True(t, backspaceFires(1))  // initial press deletes once

	// During the hold delay it must not auto-repeat...
	for d := 2; d <= backspaceDelay; d++ {
		assert.False(t, backspaceFires(d), "tick %d", d)
	}

	// ...then it repeats on the cadence after the delay.
	assert.True(t, backspaceFires(backspaceDelay+backspaceRepeat))
	assert.False(t, backspaceFires(backspaceDelay+backspaceRepeat+1))
}

func TestNameColor(t *testing.T) {
	t.Parallel()

	// Deterministic: the same id always maps to the same colour (so every client
	// colours a player's name identically), and the colour is opaque.
	first, second := NameColor("player-7"), NameColor("player-7")
	assert.Equal(t, first, second)
	assert.Equal(t, uint8(255), first.A)
}
