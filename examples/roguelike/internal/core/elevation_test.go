package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/engine"
)

// TestSeatSprite pins the ground-origin rule as it now meets the art: the sprite
// origin (the image PIXEL standing on the node's ground point) does the seating,
// and the sprite's local position carries nothing but the elevation.
func TestSeatSprite(t *testing.T) {
	t.Parallel()

	s := engine.NewSprite(nil)
	feet := engine.Vector2{X: 57, Y: 310} // 114x310 art, standing on its bottom edge

	SeatSprite(s, feet, 0)
	assert.Equal(t, feet, s.Origin, "art stands on the pixel the game named")
	assert.InDelta(t, 0.0, s.Transform().Position.Y, 1e-9, "on the ground point")

	SeatSprite(s, feet, 40)
	assert.InDelta(t, -40.0, s.Transform().Position.Y, 1e-9, "elevation lifts it")

	// Art whose ground point sits a bit above its bottom edge (feet sunk into the
	// floor) is a different origin and nothing else -- no draw-scale or art-height
	// math to keep in sync.
	sunk := engine.Vector2{X: 57, Y: 288}
	s.Transform().Scale = engine.Vector2{X: 0.5, Y: 0.5}
	SeatSprite(s, sunk, 0)
	assert.Equal(t, sunk, s.Origin)
	assert.InDelta(t, 0.0, s.Transform().Position.Y, 1e-9, "seat is scale-independent")

	require.NotPanics(t, func() { SeatSprite(nil, feet, 0) },
		"headless server: no sprite to seat")
}

// elevatedBody is a body that owns an Elevation, like a real Player or Enemy.
type elevatedBody struct {
	engine.BaseNode
	Elevation
}

// TestElevationIsViewOnly is the whole contract in one test: lifting a body moves
// what is DRAWN and nothing the simulation can see. If someone ever wires Z into
// the collision shape or the transform, this fails -- which is exactly the bug
// the ground-origin rule exists to prevent (a shot drawn in the air used to
// collide as if it were standing that far north).
func TestElevationIsViewOnly(t *testing.T) {
	t.Parallel()

	b := engine.InitNode(&elevatedBody{})
	b.Transform().Position = engine.Vector2{X: 100, Y: 200}

	feet := engine.Vector2{X: 57, Y: 310}

	sprite := engine.NewSprite(nil)
	b.AddChild(sprite)
	SeatSprite(sprite, feet, b.Z)

	assert.Zero(t, b.Z, "a new body stands on the floor")

	b.Z = 60 // levitate
	SeatSprite(sprite, feet, b.Z)

	assert.Equal(t, engine.Vector2{X: 100, Y: 200}, b.Transform().Position,
		"elevation must never move the body's ground footprint -- collision is flat")
	assert.InDelta(t, -60.0, sprite.Transform().Position.Y, 1e-9,
		"only the drawn sprite rises")
}
