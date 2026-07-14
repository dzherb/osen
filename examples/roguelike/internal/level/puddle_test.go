package level

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
)

// rippleAt fires on the FEET, not the sprite centre, and marks the wake there --
// the rest of the trail effect is GPU draw.
func TestRippleAt(t *testing.T) {
	t.Parallel()

	pgt := engine.NewTransform()

	// Centred over a 100x60 puddle: wake at the feet (cy + imgH/2 = 30+10=40).
	sgt := engine.NewTransform()
	x, y, ok := rippleAt(pgt, sgt, 100, 60, 20, 10)
	assert.True(t, ok)
	assert.InDelta(t, 50.0, x, 1e-9)
	assert.InDelta(t, 40.0, y, 1e-9)

	// Body centre above the puddle (cy = -5) but feet in it (5): still a wake.
	sgt.Position = engine.Vector2{Y: -35}
	x, y, ok = rippleAt(pgt, sgt, 100, 60, 20, 10)
	assert.True(t, ok)
	assert.InDelta(t, 50.0, x, 1e-9)
	assert.InDelta(t, 5.0, y, 1e-9)

	// Feet below the puddle: no wake.
	sgt.Position = engine.Vector2{Y: 40}
	_, _, ok = rippleAt(pgt, sgt, 100, 60, 20, 10)
	assert.False(t, ok)

	// Feet off to the side: no wake.
	sgt.Position = engine.Vector2{X: 200}
	_, _, ok = rippleAt(pgt, sgt, 100, 60, 20, 10)
	assert.False(t, ok)
}

// stepPhase gives every node a stable per-id offset inside [0, stepDist), so
// entities that start walking together don't splash in lockstep.
func TestStepPhase(t *testing.T) {
	t.Parallel()

	a := engine.InitNode(&engine.BaseNode{})
	b := engine.InitNode(&engine.BaseNode{})

	pa, pb := stepPhase(a), stepPhase(b)

	assert.GreaterOrEqual(t, pa, 0.0)
	assert.Less(t, pa, stepDist)
	assert.Equal(t, pa, stepPhase(a)) // stable for the same node
	assert.NotEqual(t, pa, pb)        // different nodes get different phases
}

// maskAt reads the silhouette bitmap and treats out-of-bounds as outside, so
// footsteps in the sprite's transparent corners spawn nothing.
func TestMaskAt(t *testing.T) {
	t.Parallel()

	// 2x2 mask, only the bottom-left cell (0,1) is water.
	mask := []bool{false, false, true, false}

	assert.True(t, maskAt(mask, 2, 2, 0, 1))   // opaque cell
	assert.False(t, maskAt(mask, 2, 2, 1, 1))  // transparent cell
	assert.False(t, maskAt(mask, 2, 2, -1, 0)) // out of bounds
	assert.False(t, maskAt(mask, 2, 2, 2, 0))  // out of bounds
}

// addRipple caps the trail at maxRipples, dropping the oldest; ageRipples ages
// them and drops the expired.
func TestRippleBuffer(t *testing.T) {
	t.Parallel()

	p := &Puddle{}
	for i := range maxRipples + 3 {
		p.addRipple(float64(i), 0)
	}

	assert.Len(t, p.ripples, maxRipples)
	assert.Equal(t, 3.0, p.ripples[0].x) // first three dropped as oldest

	p.ageRipples(rippleLife) // every wake now at/over its lifetime
	assert.Empty(t, p.ripples)
}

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

	cx, cy, feetY := reflectPlace(pgt, sgt, 100, 60, 20, 10, 0)

	assert.Equal(t, 60.0, cx)
	assert.Equal(t, 38.0, cy)
	assert.Equal(t, 48.0, feetY) // cy + 20/2

	// The mirror is feet-anchored: reflected centre = 2*feetY - cy, below the feet.
	assert.Equal(t, 58.0, 2*feetY-cy)

	// Art already standing on its own ground point (origin on the bottom edge,
	// y = imgH) mirrors about that point, with no half-height to add.
	_, cy, feetY = reflectPlace(pgt, sgt, 100, 60, 20, 20, 0)
	assert.Equal(t, cy, feetY)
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

	cx, cy, feetY := reflectPlace(pgt, sgt, 100, 60, 20, 10, 0)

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

	_, cy, feetY := reflectPlace(pgt, sgt, 100, 60, 10, 5, 24)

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

	cx, cy, _ := reflectPlace(pgt, sgt, 100, 60, 20, 10, 0)

	assert.InDelta(t, 60.0, cx, 1e-9)
	assert.InDelta(t, 38.0, cy, 1e-9)
}
