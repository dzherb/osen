package level

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/examples/roguelike/internal/core"
)

func TestGameLogCapsBacklog(t *testing.T) {
	t.Parallel()

	g := NewGameLog()
	for range logMaxLines + 5 {
		g.Push("line", core.LogGlobal)
	}

	assert.Len(t, g.lines, logMaxLines) // Push keeps only the newest logMaxLines
}

func TestGameLogRetainsFadedLines(t *testing.T) {
	t.Parallel()

	g := NewGameLog()
	g.Push("old news", core.LogGlobal)

	// Age well past the fade: the line goes invisible but is NOT dropped, so the
	// chat (which pins the log) can show it again.
	for range 100 {
		g.Update(logHold + logFade)
	}

	assert.Len(t, g.lines, 1)
}

func TestGameLogPinFreezesAge(t *testing.T) {
	t.Parallel()

	g := NewGameLog()
	pinned := true

	g.PinWhile(func() bool { return pinned })
	g.Push("hello", core.LogGlobal)

	g.Update(5) // pinned: age must not advance
	assert.Zero(t, g.lines[0].age)

	pinned = false

	g.Update(5) // unpinned: now it ages
	assert.InDelta(t, 5.0, g.lines[0].age, 0.001)
}
