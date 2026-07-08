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

// Vel returns the body's current velocity. It lets other packages read
// velocity through an interface (e.g. pickup's shover) without depending on
// the concrete type that embeds RigidBody -- Velocity itself stays a plain
// field for anything that already has the concrete type in hand.
func (r *RigidBody) Vel() Vector2 { return r.Velocity }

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
// (static boxes read globalCache).
//
// It iterates: a single pass can't satisfy a body pinned between a wall and
// another body (a shove squeezing someone into a wall) -- the second contact
// undoes the first push and the squeezed body creeps through the wall a few px
// per frame. A handful of passes converge on both contacts, so the wall wins
// and the body stays pinned instead of tunnelling. Each move recomputes the two
// boxes so a later pair in the same pass sees it.
//
// ponytail: O(iter·n²), AABB-only (circles resolve as their boxes). Add a
// broad-phase or real circle MTV if a profile ever demands it.
func (p *PhysicsWorld) Resolve(root Node) bool {
	var bodies []physicsBody

	forEachBody(root, func(b physicsBody) { bodies = append(bodies, b) })

	boxes := make([]Rect, len(bodies))
	for i, b := range bodies {
		boxes[i] = resolveBox(b)
	}

	const maxIter = 4

	moved := false

	for range maxIter {
		if !resolvePass(bodies, boxes) {
			break
		}

		moved = true
	}

	return moved
}

// resolvePass runs one push-out sweep over every body pair, updating boxes in
// place as it moves bodies so a later pair sees the move. Returns whether it
// moved anything, so Resolve can stop iterating once the configuration settles.
func resolvePass(bodies []physicsBody, boxes []Rect) bool {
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
			boxes[i] = resolveBox(a)
			boxes[j] = resolveBox(b)
			moved = true
		}
	}

	return moved
}

// resolveBox boxes a body mid-Resolve, before the caller re-sweeps globalCache.
// A static body never moves in Resolve, so its globalCache box stays valid (and
// accounts for a transformed parent, e.g. a room-offset wall). A dynamic body may
// have just been translated locally; it is a direct scene child by convention
// (see Body), so its local Transform is its world box and reflects a move that
// globalCache does not have yet.
func resolveBox(b physicsBody) Rect {
	if b.rigidBody().Static {
		return worldAABB(b)
	}

	return transformedAABB(b.Shape().AABB(), *b.Transform())
}

// ResolveStatic pushes a single body out of every static body it overlaps, by
// the same layer/mask rule as Resolve but scoped to that one body, and reading
// its *local* Transform so it works before the frame's transform sweep. It exists
// for client-side prediction: correct only the locally-controlled body against
// solid statics -- walls, and any future rock/crate -- while everything else stays
// interpolated. A full Resolve on the client would instead shove the interpolated
// remote bodies off their authoritative positions. The body must be a direct
// scene child (the Body convention). Returns true if it moved the body.
func ResolveStatic(root Node, body Collidable) bool {
	box := transformedAABB(body.Shape().AABB(), *body.Transform())
	moved := false

	walk(root, func(n Node) {
		s, ok := n.(physicsBody)
		if !ok || !s.rigidBody().Static {
			return
		}

		if body.Layer()&s.Mask() == 0 && s.Layer()&body.Mask() == 0 {
			return
		}

		mtv := aabbMTV(box, worldAABB(s))
		if mtv == (Vector2{}) {
			return
		}

		t := body.Transform()
		t.Position = t.Position.Add(mtv)
		box = transformedAABB(body.Shape().AABB(), *t) // re-box so the next static sees the move
		moved = true
	})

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
// penetration, or the zero vector if they don't overlap.
//
// Penetration is measured from the CENTERS (sum of half-extents minus center
// distance), not as the intersection box. For partial overlaps the two are
// identical, but when a small box sinks deep into a big one the intersection
// caps at the small box's size and flips the MTV to the perpendicular axis --
// a fast body knocked into a thick wall then stops being resisted along its
// motion and swims through sideways. Center-based penetration keeps growing
// with depth, so the push stays on the entry axis until the body genuinely
// crosses the big box's center.
func aabbMTV(a, b Rect) Vector2 {
	const half = 0.5

	dx := (a.Min.X + a.Max.X - b.Min.X - b.Max.X) * half // center distance, X
	px := (a.Max.X-a.Min.X+b.Max.X-b.Min.X)*half - math.Abs(dx)

	if px <= 0 {
		return Vector2{}
	}

	dy := (a.Min.Y + a.Max.Y - b.Min.Y - b.Max.Y) * half // center distance, Y
	py := (a.Max.Y-a.Min.Y+b.Max.Y-b.Min.Y)*half - math.Abs(dy)

	if py <= 0 {
		return Vector2{}
	}

	if px < py {
		if dx < 0 {
			return Vector2{X: -px}
		}

		return Vector2{X: px}
	}

	if dy < 0 {
		return Vector2{Y: -py}
	}

	return Vector2{Y: py}
}

func forEachBody(n Node, fn func(physicsBody)) {
	walk(n, func(n Node) {
		if b, ok := n.(physicsBody); ok {
			fn(b)
		}
	})
}
