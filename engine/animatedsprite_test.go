package engine

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Frame advance is headless: nil frames are fine since Update only indexes the
// slice, never draws. Verifies the fractional accumulator carries remainder
// across calls and wraps at the end.
func TestAnimatedSpriteAdvance(t *testing.T) {
	t.Parallel()

	a := NewAnimatedSprite(make([]*ebiten.Image, 4), 10) // 10 fps
	require.Equal(t, 0, a.frame)

	a.Update(0.1) // +1.0 -> frame 1
	assert.Equal(t, 1, a.frame)

	a.Update(0.25) // +2.5 -> frame 3, 0.5 carries
	assert.Equal(t, 3, a.frame)

	a.Update(0.1) // 0.5+1.0=1.5 -> +1 -> wraps to 0
	assert.Equal(t, 0, a.frame)

	a.Playing = false
	a.Update(1.0) // paused: no change
	assert.Equal(t, 0, a.frame)
}
