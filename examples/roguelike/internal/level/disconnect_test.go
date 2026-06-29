package level

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestDisconnectScreen covers the overlay's state: Show is idempotent (keeps the
// current selection), and activate dispatches the right callback per selection.
func TestDisconnectScreen(t *testing.T) {
	t.Parallel()

	var reconnected, toMenu int

	d := NewDisconnectScreen(func() { reconnected++ }, func() { toMenu++ })

	assert.False(t, d.IsShown())

	d.Show()
	assert.True(t, d.IsShown())

	// Reconnect (selection 0).
	d.selected = 0
	d.activate()
	assert.Equal(t, 1, reconnected)
	assert.Equal(t, 0, toMenu)

	// Main Menu (selection 1).
	d.selected = 1
	d.activate()
	assert.Equal(t, 1, reconnected)
	assert.Equal(t, 1, toMenu)

	// Show is idempotent: re-showing doesn't reset a moved cursor.
	d.Show()
	assert.Equal(t, 1, d.selected)
}
