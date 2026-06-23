package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func makeBody(pos Vector2, hw, hh float64) *Body {
	b := NewBody(RectShape{HalfWidth: hw, HalfHeight: hh})
	b.Transform().Position = pos

	return b
}

func setupPhysics(bodies ...*Body) (*Group, *PhysicsWorld) {
	root := NewGroup()
	for _, b := range bodies {
		root.AddChild(b)
	}

	return root, NewPhysicsWorld()
}

func TestIntegrateGravity(t *testing.T) {
	t.Parallel()

	b := makeBody(Vector2{0, 0}, 10, 10)
	_, p := setupPhysics(b)
	p.Gravity = Vector2{Y: 100}
	p.Integrate(b.Parent(), 0.5)

	// v = g*dt = 50; pos = v*dt = 25.
	assert.InDelta(t, 50, b.Velocity.Y, 1e-9)
	assert.InDelta(t, 25, b.Transform().Position.Y, 1e-9)
}

func TestStaticBodyDoesNotMove(t *testing.T) {
	t.Parallel()

	b := NewStaticBody(RectShape{HalfWidth: 10, HalfHeight: 10})
	_, p := setupPhysics(b)
	p.Integrate(b.Parent(), 1.0)
	assert.Equal(t, Vector2{}, b.Transform().Position)
	assert.Equal(t, Vector2{}, b.Velocity)
}

func TestResolvePushesOutOfStaticAndRests(t *testing.T) {
	t.Parallel()

	// Dynamic body sunk 4px into the top of a static floor; least-overlap axis
	// is Y, so it should be pushed up and its downward velocity killed.
	floor := NewStaticBody(RectShape{HalfWidth: 100, HalfHeight: 10})
	floor.Transform().Position = Vector2{X: 0, Y: 100}

	actor := makeBody(Vector2{X: 0, Y: 84}, 8, 8) // bottom at 92, floor top at 90
	actor.Velocity = Vector2{Y: 200}

	root, p := setupPhysics(floor, actor)
	refreshTransforms(root, NewTransform())

	assert.True(t, p.Resolve(root))
	refreshTransforms(root, NewTransform())

	assert.InDelta(t, 82, actor.Transform().Position.Y, 1e-9) // bottom now == floor top
	assert.Zero(t, actor.Velocity.Y)
	assert.Equal(t, Vector2{X: 0, Y: 100}, floor.Transform().Position) // static unmoved
}

func TestResolveLeastPenetrationAxis(t *testing.T) {
	t.Parallel()

	// Deep horizontal overlap, shallow vertical -> resolve on Y.
	a := Rect{Min: Vector2{0, 0}, Max: Vector2{20, 20}}
	b := Rect{Min: Vector2{5, 18}, Max: Vector2{25, 38}}
	mtv := aabbMTV(a, b)
	assert.Zero(t, mtv.X)
	assert.InDelta(t, -2, mtv.Y, 1e-9) // push a up out of b
}
