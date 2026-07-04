package level

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/examples/roguelike/internal/core"
)

// TestChatRecall walks the bash-style Up/Down history navigation directly
// through the recall helpers (the key handling in Update needs ebiten input).
func TestChatRecall(t *testing.T) {
	t.Parallel()

	var h core.CmdHistory
	h.Add("/a")
	h.Add("/b")
	h.Add("/c")

	c := NewChat(func(string) {})
	c.WithHistory(&h)
	c.resetRecall() // opening the chat parks the cursor past the newest

	c.field.Text = "draft" // an in-progress line before browsing

	c.recallOlder()
	assert.Equal(t, "/c", c.field.Text) // Up: newest first
	c.recallOlder()
	assert.Equal(t, "/b", c.field.Text)
	c.recallOlder()
	assert.Equal(t, "/a", c.field.Text)
	c.recallOlder()
	assert.Equal(t, "/a", c.field.Text) // clamped at the oldest

	c.recallNewer()
	assert.Equal(t, "/b", c.field.Text)
	c.recallNewer()
	assert.Equal(t, "/c", c.field.Text)
	c.recallNewer()
	assert.Equal(t, "draft", c.field.Text) // past the newest: the stashed draft
	c.recallNewer()
	assert.Equal(t, "draft", c.field.Text) // clamped at the draft
}

// TestChatRecallEmpty is a no-op when there's no history (or none wired).
func TestChatRecallEmpty(t *testing.T) {
	t.Parallel()

	c := NewChat(func(string) {})
	c.field.Text = "typed"
	c.resetRecall()

	c.recallOlder()
	c.recallNewer()
	assert.Equal(t, "typed", c.field.Text) // untouched with no history
}

// TestChatSendLine covers sendLine directly (the Enter branch of Update, which
// itself needs ebiten input to drive -- see the package comment above).
func TestChatSendLine(t *testing.T) {
	t.Parallel()

	var sent string

	c := NewChat(func(s string) { sent = s })
	c.open = true
	c.field.Text = "hello"

	c.sendLine()
	assert.Equal(t, "hello", sent)
	assert.Empty(t, c.field.Text) // sent line is cleared, not left as a draft
	assert.False(t, c.open)
}

// TestChatSendLineEmptyJustCloses matches the doc comment: an empty (or
// whitespace-only) line closes without calling send, but the field is still
// cleared -- unlike Escape, a deliberate Enter never leaves a draft behind.
func TestChatSendLineEmptyJustCloses(t *testing.T) {
	t.Parallel()

	called := false

	c := NewChat(func(string) { called = true })
	c.open = true
	c.field.Text = "  \t "

	c.sendLine()
	assert.False(t, called)
	assert.False(t, c.open)
	assert.Empty(t, c.field.Text)
}

// TestChatJustClosed covers the one-frame JustClosed signal: set by whatever
// closes the chat, cleared by the next Update -- regardless of open state, so
// a caller (e.g. PauseMenu.SuppressWhile) reading it right after sendLine sees
// true, but the following frame sees false again.
func TestChatJustClosed(t *testing.T) {
	t.Parallel()

	c := NewChat(func(string) {})
	c.open = true
	c.field.Text = "hi"

	assert.False(t, c.JustClosed()) // nothing closed it yet

	c.sendLine()
	assert.True(t, c.JustClosed())

	c.Update(0) // next frame's Update always resets it first thing
	assert.False(t, c.JustClosed())
}
