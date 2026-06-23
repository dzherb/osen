package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTimerOneShot(t *testing.T) {
	t.Parallel()

	tm := NewTimer(1.0, true)

	tm.Update(0.4)
	assert.False(t, tm.IsFinished())
	assert.InDelta(t, 0.6, tm.TimeLeft(), 1e-9)

	tm.Update(0.4)
	assert.False(t, tm.IsFinished())

	tm.Update(0.4) // total 1.2 >= 1.0
	assert.True(t, tm.IsFinished())
	assert.Equal(t, 0.0, tm.TimeLeft())

	tm.Update(1.0) // stays finished, does not restart
	assert.True(t, tm.IsFinished())
}

func TestTimerRepeating(t *testing.T) {
	t.Parallel()

	tm := NewTimer(1.0, false)

	tm.Update(0.6)
	assert.False(t, tm.IsFinished())

	tm.Update(0.6) // 1.2 -> fires, carries 0.2 to keep cadence
	assert.True(t, tm.IsFinished())
	assert.InDelta(t, 0.8, tm.TimeLeft(), 1e-9)

	tm.Update(0.1) // pulse clears, no fire
	assert.False(t, tm.IsFinished())

	tm.Update(0.8) // ~0.2+0.1+0.8 = 1.1 -> fires again
	assert.True(t, tm.IsFinished())
}

func TestTimerReset(t *testing.T) {
	t.Parallel()

	tm := NewTimer(1.0, true)
	tm.Update(1.0)
	assert.True(t, tm.IsFinished())

	tm.Reset()
	assert.False(t, tm.IsFinished())
	assert.Equal(t, 1.0, tm.TimeLeft())
}
