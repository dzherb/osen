package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func makeCS(pos Vector2, hw, hh float64) *CollisionShape {
	cs := NewCollisionShape(RectShape{HalfWidth: hw, HalfHeight: hh})
	cs.Transform().Position = pos

	return cs
}

func setupWorld(shapes ...*CollisionShape) (*Group, *CollisionWorld) {
	root := NewGroup()
	for _, s := range shapes {
		root.AddChild(s)
	}

	refreshTransforms(root, NewTransform())

	return root, NewCollisionWorld()
}

// --- CollisionWorld ---

func TestCollisionOverlap(t *testing.T) {
	t.Parallel()

	a := makeCS(Vector2{0, 0}, 10, 10)
	b := makeCS(Vector2{5, 5}, 10, 10)
	root, world := setupWorld(a, b)
	world.Step(root)
	assert.True(t, a.IsColliding())
	assert.True(t, b.IsColliding())
}

func TestCollisionNoOverlap(t *testing.T) {
	t.Parallel()

	a := makeCS(Vector2{0, 0}, 5, 5)
	b := makeCS(Vector2{20, 0}, 5, 5)
	root, world := setupWorld(a, b)
	world.Step(root)
	assert.False(t, a.IsColliding())
	assert.False(t, b.IsColliding())
}

func TestCollisionJustEntered(t *testing.T) {
	t.Parallel()

	a := makeCS(Vector2{0, 0}, 10, 10)
	b := makeCS(Vector2{5, 5}, 10, 10)
	root, world := setupWorld(a, b)

	world.Step(root)
	assert.Len(t, a.JustEntered(), 1)

	world.Step(root) // still overlapping — no longer "just entered"
	assert.Empty(t, a.JustEntered())
}

func TestCollisionJustExited(t *testing.T) {
	t.Parallel()

	a := makeCS(Vector2{0, 0}, 10, 10)
	b := makeCS(Vector2{5, 5}, 10, 10)
	root, world := setupWorld(a, b)

	world.Step(root)

	b.Transform().Position = Vector2{100, 100}

	refreshTransforms(root, NewTransform())
	world.Step(root)

	assert.False(t, a.IsColliding())
	assert.Len(t, a.JustExited(), 1)
}

func TestCollisionLayerMaskFiltering(t *testing.T) {
	t.Parallel()

	a := makeCS(Vector2{0, 0}, 10, 10)
	b := makeCS(Vector2{5, 5}, 10, 10)
	// Disjoint layers: neither listens to the other's layer.
	a.SetLayer(1)
	a.SetMask(1)
	b.SetLayer(2)
	b.SetMask(2)
	root, world := setupWorld(a, b)
	world.Step(root)
	assert.False(t, a.IsColliding())
	assert.False(t, b.IsColliding())
}

// --- PickingSystem ---

func TestPickingHit(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	cs := NewCollisionShape(RectShape{HalfWidth: 10, HalfHeight: 10})
	root.AddChild(cs)
	refreshTransforms(root, NewTransform())

	ps := NewPickingSystem()
	ps.Update(root, Vector2{0, 0}, false)
	assert.Equal(t, cs, ps.Hovered())
	assert.True(t, cs.IsHovered())
	assert.True(t, cs.HoverEntered())
}

func TestPickingMiss(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	cs := NewCollisionShape(RectShape{HalfWidth: 10, HalfHeight: 10})
	root.AddChild(cs)
	refreshTransforms(root, NewTransform())

	ps := NewPickingSystem()
	ps.Update(root, Vector2{0, 0}, false)     // hit
	ps.Update(root, Vector2{100, 100}, false) // miss
	assert.Nil(t, ps.Hovered())
	assert.False(t, cs.IsHovered())
	assert.True(t, cs.HoverExited())
}

func TestPickingJustPressed(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	cs := NewCollisionShape(RectShape{HalfWidth: 10, HalfHeight: 10})
	root.AddChild(cs)
	refreshTransforms(root, NewTransform())

	ps := NewPickingSystem()
	ps.Update(root, Vector2{0, 0}, false) // hover, no press
	assert.False(t, cs.JustPressed())

	ps.Update(root, Vector2{0, 0}, true) // press begins
	assert.True(t, cs.JustPressed())
	assert.True(t, cs.IsPressed())

	ps.Update(root, Vector2{0, 0}, false) // released
	assert.True(t, cs.JustReleased())
	assert.False(t, cs.IsPressed())
}

// TestResolveStatic checks the scoped client-prediction push-out: one body is
// moved out of an overlapping static along the least-penetration axis, and a
// body already clear isn't moved.
func TestResolveStatic(t *testing.T) {
	t.Parallel()

	root := NewGroup()

	wall := NewStaticBody(RectShape{HalfWidth: 50, HalfHeight: 50})
	wall.Transform().Position = Vector2{X: 100}

	body := NewBody(RectShape{HalfWidth: 10, HalfHeight: 10})
	body.Transform().Position = Vector2{X: 55} // overlaps the wall by 15 in X

	root.AddChild(wall)
	root.AddChild(body)
	refreshTransforms(root, NewTransform())

	assert.True(t, ResolveStatic(root, body))
	assert.InDelta(
		t,
		40.0,
		body.Transform().Position.X,
		1e-9,
	) // right edge now on the wall's left face
	assert.InDelta(
		t,
		0.0,
		body.Transform().Position.Y,
		1e-9,
	) // pushed on X only (least penetration)

	refreshTransforms(root, NewTransform())
	assert.False(t, ResolveStatic(root, body)) // just touching, no overlap: no move
}
