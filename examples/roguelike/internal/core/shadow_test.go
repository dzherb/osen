package core

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
)

func TestShadowRect(t *testing.T) {
	t.Parallel()
	// At zoom 1: width scales by shadowWidthMul, height by shadowFlatten, and the
	// ellipse centres exactly on the node origin -- which IS the caster's ground
	// point (see elevation.go), so there is no offset to apply.
	g := engine.Transform{
		Position: engine.Vector2{X: 100, Y: 200},
		Scale:    engine.Vector2{X: 1, Y: 1},
	}
	cx, cy, ew, eh := shadowRect(g, 24)
	assert.Equal(t, 100.0, cx)
	assert.Equal(t, 200.0, cy)
	assert.InEpsilon(t, 24*shadowWidthMul, ew, 1e-9)
	assert.InEpsilon(t, ew*shadowFlatten, eh, 1e-9)

	// Camera zoom (baked into Scale) grows the ellipse but never moves it off the
	// origin: an airborne caster's sprite lifts, its shadow does not.
	g.Scale = engine.Vector2{X: 2, Y: 2}
	cx2, cy2, ew2, _ := shadowRect(g, 24)
	assert.Equal(t, 100.0, cx2)
	assert.Equal(t, 200.0, cy2)
	assert.InEpsilon(t, ew*2, ew2, 1e-9)
}

func TestShadowStampAlpha(t *testing.T) {
	t.Parallel()
	// Opaque core, fully transparent past the rim, and monotonically fading in
	// between -- so the baked stamp reads as a soft-edged disc.
	assert.Equal(t, 1.0, shadowStampAlpha(0, 0))           // centre
	assert.Equal(t, 1.0, shadowStampAlpha(shadowInner, 0)) // edge of the solid core
	assert.Equal(t, 0.0, shadowStampAlpha(1, 0))           // rim along the axis
	assert.Equal(t, 0.0, shadowStampAlpha(1, 1))           // corner, well outside

	mid := shadowStampAlpha((shadowInner+1)/2, 0)
	assert.Greater(t, mid, 0.0)
	assert.Less(t, mid, 1.0)
}
