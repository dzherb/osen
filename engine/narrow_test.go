package engine

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func makeCircle(pos Vector2, r float64) *CollisionShape {
	cs := NewCollisionShape(CircleShape{Radius: r})
	cs.Transform().Position = pos

	return cs
}

// Two circles whose bounding boxes overlap in a corner but whose bodies don't:
// the headline case AABB-only collision got wrong.
func TestNarrowCirclesMissInCorner(t *testing.T) {
	t.Parallel()

	a := makeCircle(Vector2{0, 0}, 10)
	b := makeCircle(Vector2{15, 15}, 10) // dist ~21.2 > 20, but boxes overlap [5,10]^2
	root, world := setupWorld(a, b)
	world.Step(root)

	assert.False(t, a.IsColliding())
	assert.False(t, b.IsColliding())
}

func TestNarrowCirclesOverlap(t *testing.T) {
	t.Parallel()

	a := makeCircle(Vector2{0, 0}, 10)
	b := makeCircle(Vector2{10, 10}, 10) // dist ~14.1 < 20
	root, world := setupWorld(a, b)
	world.Step(root)

	assert.True(t, a.IsColliding())
	assert.True(t, b.IsColliding())
}

func TestNarrowCircleRectCorner(t *testing.T) {
	t.Parallel()

	rect := makeCS(Vector2{0, 0}, 10, 10)
	circ := makeCircle(Vector2{14, 14}, 5) // nearest corner (10,10) is ~5.66 away > 5
	root, world := setupWorld(rect, circ)
	world.Step(root)

	assert.False(t, rect.IsColliding())
}

func TestNarrowCircleRectOverlap(t *testing.T) {
	t.Parallel()

	rect := makeCS(Vector2{0, 0}, 10, 10)
	circ := makeCircle(Vector2{12, 12}, 5) // corner (10,10) ~2.83 away < 5
	root, world := setupWorld(rect, circ)
	world.Step(root)

	assert.True(t, rect.IsColliding())
}

// A box rotated 45° is a diamond; its AABB grows to ~±14.14 but along the
// diagonal the body only reaches ~7.07. A small box parked in that slack
// overlaps the AABB but not the rotated body.
func TestNarrowRotatedRectMissesInAABBSlack(t *testing.T) {
	t.Parallel()

	diamond := makeCS(Vector2{0, 0}, 10, 10)
	diamond.Transform().Rotation = math.Pi / 4

	box := makeCS(Vector2{13, 13}, 2, 2) // inside diamond's AABB, outside the diamond
	root, world := setupWorld(diamond, box)
	world.Step(root)

	assert.False(t, diamond.IsColliding())
}

func TestNarrowRotatedRectOverlap(t *testing.T) {
	t.Parallel()

	diamond := makeCS(Vector2{0, 0}, 10, 10)
	diamond.Transform().Rotation = math.Pi / 4

	box := makeCS(Vector2{5, 5}, 2, 2) // x+y=10 < 14.14: inside the diamond
	root, world := setupWorld(diamond, box)
	world.Step(root)

	assert.True(t, diamond.IsColliding())
}
