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

func TestResolveSqueezeNoTunnel(t *testing.T) {
	t.Parallel()

	// A victim pinned between a static wall and a body shoving it into that wall
	// (a knockback chaser). A single resolve pass can't satisfy both contacts --
	// the shove undoes the wall push-out each frame and the victim creeps through.
	// Resolve must iterate so the victim stays pinned at the wall's inner face.
	wall := NewStaticBody(RectShape{HalfWidth: 50, HalfHeight: 50})
	wall.Transform().Position = Vector2{X: 100, Y: 0} // spans x 50..150; inner face x=50

	victim := makeBody(Vector2{X: 39, Y: 0}, 10, 10) // right edge 49, just inside
	pusher := makeBody(Vector2{X: 15, Y: 0}, 10, 10)

	root, p := setupPhysics(wall, victim, pusher)
	p.Gravity = Vector2{} // top-down: no falling to muddy the X squeeze

	for range 120 {
		pusher.Velocity = Vector2{X: 600} // sustained shove toward the wall each frame

		p.Integrate(root, 1.0/60)
		refreshTransforms(root, NewTransform())

		if p.Resolve(root) {
			refreshTransforms(root, NewTransform())
		}
	}

	// Victim stays on the interior side pinned near the inner face (center ~40,
	// right edge ~50) -- never squeezed through to the far side (center > 150).
	assert.Less(t, victim.Transform().Position.X, 45.0)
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

// TestMTVDeepPenetrationKeepsEntryAxis: a small body sunk into a big wall deeper
// than its own height must still be pushed back out the way it came (X), not
// sideways. Intersection-based overlap caps at the body's height and flips the
// axis here -- the knockback-through-wall tunnel (one 30Hz server tick moved a
// body further than its height, then the wall stopped resisting along X).
func TestMTVDeepPenetrationKeepsEntryAxis(t *testing.T) {
	t.Parallel()

	// Wall spans x [-160,16], full room height. Body 20x16, sunk 18.7px past the
	// inner face: intersection overlapX=18.7 > overlapY=16 (its height), but the
	// true center penetration on Y is huge, so X must win.
	wall := Rect{Min: Vector2{-160, 0}, Max: Vector2{16, 768}}
	body := Rect{Min: Vector2{-12.7, 376}, Max: Vector2{7.3, 392}}

	mtv := aabbMTV(body, wall)
	assert.Zero(t, mtv.Y, "deep penetration must not flip the push to the perpendicular axis")
	// Center-based penetration = half-extents sum (10+88) - center distance
	// (69.3) = 28.7: exactly what lands the body's left edge back on the inner
	// face (-12.7 + 28.7 = 16).
	assert.InDelta(t, 28.7, mtv.X, 1e-9)
}
