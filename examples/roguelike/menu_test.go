package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/examples/roguelike/internal/core"
)

// TestMenuActivate covers the page/selection state machine: terminal picks set
// choice+picked, navigation picks only move between pages.
func TestMenuActivate(t *testing.T) {
	t.Parallel()

	// Root "Play" -> world-name entry, remembering to start single-player.
	m := &mainMenu{page: 0, sel: 0}
	m.activate()
	assert.False(t, m.picked)
	assert.Equal(t, 3, m.page)
	assert.Equal(t, choicePlay, m.worldNext)
	assert.Equal(t, 0, m.worldBack)

	// Root "Play Co-op" -> open submenu, no pick yet.
	m = &mainMenu{page: 0, sel: 1}
	m.activate()
	assert.False(t, m.picked)
	assert.Equal(t, 1, m.page)

	// Submenu "Host" -> world-name entry, remembering to host.
	m = &mainMenu{page: 1, sel: 0}
	m.activate()
	assert.False(t, m.picked)
	assert.Equal(t, 3, m.page)
	assert.Equal(t, choiceHost, m.worldNext)
	assert.Equal(t, 1, m.worldBack)

	// Submenu "Join" -> open the address entry page, no pick yet.
	m = &mainMenu{page: 1, sel: 1}
	m.activate()
	assert.False(t, m.picked)
	assert.Equal(t, 2, m.page)

	// Submenu "Back" -> return to root, no pick.
	m = &mainMenu{page: 1, sel: 2}
	m.activate()
	assert.False(t, m.picked)
	assert.Equal(t, 0, m.page)

	// Root "Settings" -> open the shared settings screen, no pick.
	m = &mainMenu{page: 0, sel: 2}
	m.activate()
	assert.False(t, m.picked)
	assert.NotNil(t, m.settings)

	// Root "Exit" -> terminal pick.
	m = &mainMenu{page: 0, sel: 3}
	m.activate()
	assert.True(t, m.picked)
	assert.Equal(t, choiceExit, m.choice)

	// items() length matches each page's option count.
	assert.Len(t, (&mainMenu{page: 0}).items(), 4)
	assert.Len(t, (&mainMenu{page: 1}).items(), 3)

	// world() falls back to the default when the name field is empty.
	assert.Equal(t, defaultWorld, (&mainMenu{}).world())
	assert.Equal(t, "dungeon2", (&mainMenu{worldName: core.TextField{Text: "dungeon2"}}).world())
}
