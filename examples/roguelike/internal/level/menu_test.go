package level

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
)

// TestPauseMenuJustClosed covers the one-frame JustClosed signal via setMode
// directly (the key handling in Update needs ebiten input): set only on a
// transition into menuClosed, cleared by the next Update regardless of mode.
func TestPauseMenuJustClosed(t *testing.T) {
	t.Parallel()

	m := NewPauseMenu(engine.NewEngine(320, 240), false, func() {})

	assert.False(t, m.JustClosed()) // never opened, nothing to close

	m.setMode(menuMain)
	assert.False(t, m.JustClosed()) // opening isn't closing

	m.setMode(menuClosed)
	assert.True(t, m.JustClosed())

	m.Update(0) // next frame's Update always resets it first thing
	assert.False(t, m.JustClosed())
}

// TestPauseMenuSetModeNoopSameMode guards against setMode(menuClosed) firing
// JustClosed again while already closed (e.g. a stray call), which would wrongly
// keep suppressing chat/menu for another frame.
func TestPauseMenuSetModeNoopSameMode(t *testing.T) {
	t.Parallel()

	m := NewPauseMenu(engine.NewEngine(320, 240), false, func() {})

	m.setMode(menuClosed) // already closed
	assert.False(t, m.JustClosed())
}
