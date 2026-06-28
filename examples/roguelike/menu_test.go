package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestMenuActivate covers the page/selection state machine: terminal picks set
// choice+picked, navigation picks only move between pages.
func TestMenuActivate(t *testing.T) {
	t.Parallel()

	// Root "Play" -> pick single-player.
	m := &mainMenu{page: 0, sel: 0}
	m.activate()
	assert.True(t, m.picked)
	assert.Equal(t, choicePlay, m.choice)

	// Root "Play Co-op" -> open submenu, no pick yet.
	m = &mainMenu{page: 0, sel: 1}
	m.activate()
	assert.False(t, m.picked)
	assert.Equal(t, 1, m.page)

	// Submenu "Host" / "Join" -> terminal picks.
	m = &mainMenu{page: 1, sel: 0}
	m.activate()
	assert.True(t, m.picked)
	assert.Equal(t, choiceHost, m.choice)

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

	// items() length matches each page's option count.
	assert.Len(t, (&mainMenu{page: 0}).items(), 3)
	assert.Len(t, (&mainMenu{page: 1}).items(), 3)
}
