package level

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
)

// reflectPlace is the only puddle logic that isn't GPU draw: it maps a sprite
// into the puddle's local buffer and finds the feet line to mirror about. The
// composite/wobble is ebiten and covered by the `make run` integration pass.
func TestReflectPlace(t *testing.T) {
	t.Parallel()

	// Puddle at the world origin, identity scale; buffer 100x60. A sprite 20 tall
	// sitting 10 right / 8 down of the puddle centre lands at buffer (60, 38), and
	// its feet (bottom edge) are half a height below the centre.
	pgt := engine.NewTransform()
	sgt := engine.NewTransform()
	sgt.Position = engine.Vector2{X: 10, Y: 8}

	cx, cy, feetY := reflectPlace(pgt, sgt, 100, 60, 20, 0)

	assert.Equal(t, 60.0, cx)
	assert.Equal(t, 38.0, cy)
	assert.Equal(t, 48.0, feetY) // cy + 20/2

	// The mirror is feet-anchored: reflected centre = 2*feetY - cy, below the feet.
	assert.Equal(t, 58.0, 2*feetY-cy)
}

// Camera zoom is baked into both transforms during draw. reflectPlace must
// strip it (sgt.Scale / pgt.Scale) so the feet line stays at the sprite's true
// height -- before the fix the reflection scaled twice and drifted outward.
func TestReflectPlaceZoom(t *testing.T) {
	t.Parallel()

	const zoom = 2.0

	pgt := engine.NewTransform()
	pgt.Scale = engine.Vector2{X: zoom, Y: zoom}
	sgt := engine.NewTransform()
	sgt.Scale = engine.Vector2{X: zoom, Y: zoom}             // sprite local 1 * zoom
	sgt.Position = engine.Vector2{X: 10 * zoom, Y: 8 * zoom} // local (10,8) about origin

	cx, cy, feetY := reflectPlace(pgt, sgt, 100, 60, 20, 0)

	assert.InDelta(t, 60.0, cx, 1e-9)    // 50 + 10 local, zoom removed
	assert.InDelta(t, 38.0, cy, 1e-9)    // 30 + 8 local
	assert.InDelta(t, 48.0, feetY, 1e-9) // local scale 1, NOT zoomed (would be 58)
}

// A lift pushes the mirror line below the sprite, so flying things (projectiles)
// reflect detached from the ground.
func TestReflectPlaceLift(t *testing.T) {
	t.Parallel()

	pgt := engine.NewTransform()
	sgt := engine.NewTransform()

	_, cy, feetY := reflectPlace(pgt, sgt, 100, 60, 10, 24)

	assert.InDelta(t, cy+5+24, feetY, 1e-9) // cy + imgH/2 + lift
}

// A moved/zoomed puddle still maps the sprite to the same local spot: Unapply
// removes the puddle transform (and, in real draws, the shared camera) so the
// reflection tracks the puddle regardless of where it sits on screen.
func TestReflectPlaceFollowsPuddle(t *testing.T) {
	t.Parallel()

	pgt := engine.NewTransform()
	pgt.Position = engine.Vector2{X: 500, Y: 300}
	sgt := engine.NewTransform()
	sgt.Position = engine.Vector2{X: 510, Y: 308} // same +10,+8 offset, shifted world

	cx, cy, _ := reflectPlace(pgt, sgt, 100, 60, 20, 0)

	assert.InDelta(t, 60.0, cx, 1e-9)
	assert.InDelta(t, 38.0, cy, 1e-9)
}
