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
