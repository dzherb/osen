package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/engine"
)

// TestSeatSprite pins the one formula that maps the ground-origin rule onto the
// art: a centre-pivoted sprite is pushed up half its drawn height so its bottom
// edge lands on the origin, then lifted by the elevation.
func TestSeatSprite(t *testing.T) {
	t.Parallel()

	s := engine.NewSprite(nil)

	SeatSprite(s, 300, 0)
	assert.InDelta(t, -150.0, s.Transform().Position.Y, 1e-9, "feet on the ground origin")

	SeatSprite(s, 300, 40)
	assert.InDelta(t, -190.0, s.Transform().Position.Y, 1e-9, "elevation lifts it further")

	// The sprite's own draw scale maps art pixels to world units, so halving the
	// scale halves the seat -- re-drawing art at another resolution needs no
	// change here.
	s.Transform().Scale = engine.Vector2{X: 0.5, Y: 0.5}
	SeatSprite(s, 300, 0)
	assert.InDelta(t, -75.0, s.Transform().Position.Y, 1e-9, "seat follows the draw scale")

	require.NotPanics(t, func() { SeatSprite(nil, 300, 0) }, "headless server: no sprite to seat")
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

	sprite := engine.NewSprite(nil)
	b.AddChild(sprite)
	SeatSprite(sprite, 300, b.Z)

	assert.Zero(t, b.Z, "a new body stands on the floor")

	b.Z = 60 // levitate
	SeatSprite(sprite, 300, b.Z)

	assert.Equal(t, engine.Vector2{X: 100, Y: 200}, b.Transform().Position,
		"elevation must never move the body's ground footprint -- collision is flat")
	assert.InDelta(t, -210.0, sprite.Transform().Position.Y, 1e-9,
		"only the drawn sprite rises")
}
