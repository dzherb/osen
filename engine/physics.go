package engine

import "math"

// RigidBody is an embeddable mixin carrying physics state, like CollisionState
// and HoverState. Embed it in any Collidable node and PhysicsWorld will move it
// -- a custom Player can be a physics body directly, no Body wrapper. Fields are
// exported so any package can set them.
//
// GravityScale defaults to 0 (top-down); set it to 1 for a falling body. See
// Body for a ready-made standalone type.
type RigidBody struct {
	Velocity     Vector2
	GravityScale float64
	Static       bool // immovable (walls, ground); never integrated or pushed
}

func (r *RigidBody) rigidBody() *RigidBody { return r }

// physicsBody is the capability PhysicsWorld operates on: a Collidable that
// carries RigidBody state. Both the standalone Body and any custom node that
// embeds RigidBody + implements Collidable satisfy it.
type physicsBody interface {
	Collidable
	rigidBody() *RigidBody
}

// Body is a ready-made solid, moving Collidable -- a RigidBody with a shape, so
// "a box that falls and collides" needs no custom type. Add the visual as a
// child so resolution moves it along.
//
// Because resolution writes a world-space push straight into the local
// Transform, keep Bodies as direct children of the scene (un-rotated,
// un-scaled parent), the same convention games use for top-level actors.
type Body struct {
	BaseNode
	CollisionState
	RigidBody
	collisionLayers

	Sh Shape
}

func NewBody(shape Shape) *Body {
	return InitNode(&Body{
		RigidBody:       RigidBody{GravityScale: 1},
		collisionLayers: collisionLayers{layer: 1, mask: maskAll},
		Sh:              shape,
	})
}

func NewStaticBody(shape Shape) *Body {
	b := NewBody(shape)
	b.Static = true

	return b
}

func (b *Body) Shape() Shape { return b.Sh }

// PhysicsWorld integrates and resolves physics bodies. Like CollisionWorld it
// walks the tree each step -- no registration. Gravity is a plain field
// (px/s^2, +Y down) you can tune or zero per game.
type PhysicsWorld struct {
	Gravity Vector2
}

func NewPhysicsWorld() *PhysicsWorld {
	return &PhysicsWorld{Gravity: Vector2{Y: 980}} //nolint:mnd
}

// Integrate applies gravity and velocity to every dynamic body. Run it before
// the transform sweep so moved positions propagate this frame.
func (p *PhysicsWorld) Integrate(root Node, dt float64) {
	forEachBody(root, func(b physicsBody) {
		rb := b.rigidBody()
		if rb.Static {
			return
		}

		rb.Velocity = rb.Velocity.Add(p.Gravity.Scale(rb.GravityScale * dt))

		t := b.Transform()
		t.Position = t.Position.Add(rb.Velocity.Scale(dt))
	})
}

// Resolve pushes overlapping bodies apart along the axis of least penetration
// and cancels velocity into the contact. Returns true if anything moved, so the
// caller can re-settle transforms. Needs an up-to-date transform sweep first
// (worldAABB reads globalCache).
//
// ponytail: single O(n²) pass over bodies, AABB-only (circles resolve as their
// boxes). Add a broad-phase / iteration count / real circle MTV if a profile or
// jitter ever demands it.
func (p *PhysicsWorld) Resolve(root Node) bool {
	var bodies []physicsBody

	forEachBody(root, func(b physicsBody) { bodies = append(bodies, b) })

	// One transform per body up front: separate() only writes local Transforms,
	// it never touches globalCache, so every worldAABB in this pass would return
	// the same box anyway (it is re-settled by the caller after Resolve).
	boxes := make([]Rect, len(bodies))
	for i, b := range bodies {
		boxes[i] = worldAABB(b)
	}

	moved := false

	for i := range bodies {
		for j := i + 1; j < len(bodies); j++ {
			a, b := bodies[i], bodies[j]
			if a.rigidBody().Static && b.rigidBody().Static {
				continue
			}

			if a.Layer()&b.Mask() == 0 && b.Layer()&a.Mask() == 0 {
				continue
			}

			mtv := aabbMTV(boxes[i], boxes[j])
			if mtv == (Vector2{}) {
				continue
			}

			separate(a, b, mtv)

			moved = true
		}
	}

	return moved
}

// separate applies the minimum translation vector mtv (which moves a off b):
// a static partner takes the full push onto the other; two dynamic bodies split
// it. Velocity into the contact axis is zeroed so bodies rest instead of
// jittering.
func separate(a, b physicsBody, mtv Vector2) {
	switch {
	case a.rigidBody().Static:
		translate(b, mtv.Scale(-1))
		cancelVelocity(b, mtv)
	case b.rigidBody().Static:
		translate(a, mtv)
		cancelVelocity(a, mtv)
	default:
		const half = 0.5

		translate(a, mtv.Scale(half))
		translate(b, mtv.Scale(-half))
		cancelVelocity(a, mtv)
		cancelVelocity(b, mtv)
	}
}

func translate(b physicsBody, delta Vector2) {
	t := b.Transform()
	t.Position = t.Position.Add(delta)
}

func cancelVelocity(b physicsBody, mtv Vector2) {
	rb := b.rigidBody()
	if mtv.X != 0 {
		rb.Velocity.X = 0
	} else {
		rb.Velocity.Y = 0
	}
}

// aabbMTV returns the vector that moves a out of b along the axis of least
// overlap, or the zero vector if they don't overlap.
func aabbMTV(a, b Rect) Vector2 {
	overlapX := math.Min(a.Max.X, b.Max.X) - math.Max(a.Min.X, b.Min.X)
	overlapY := math.Min(a.Max.Y, b.Max.Y) - math.Max(a.Min.Y, b.Min.Y)

	if overlapX <= 0 || overlapY <= 0 {
		return Vector2{}
	}

	if overlapX < overlapY {
		if (a.Min.X + a.Max.X) < (b.Min.X + b.Max.X) {
			return Vector2{X: -overlapX}
		}

		return Vector2{X: overlapX}
	}

	if (a.Min.Y + a.Max.Y) < (b.Min.Y + b.Max.Y) {
		return Vector2{Y: -overlapY}
	}

	return Vector2{Y: overlapY}
}

func forEachBody(n Node, fn func(physicsBody)) {
	if b, ok := n.(physicsBody); ok {
		fn(b)
	}

	for _, child := range n.Children() {
		forEachBody(child, fn)
	}
}
