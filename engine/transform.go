package engine

import "math"

// Transform maps a node's local space into its parent's space:
//
//	parentSpacePoint = Position + Rotate(Rotation) * (localPoint * Scale)
//
// This is intentionally a flat struct stored by value inside BaseNode (not in
// some separate "state" blob) -- coordinates are referenced from a lot of
// places (rendering, collision, picking), and a node owning its own transform
// directly is simpler than indirecting through anything else.
type Transform struct {
	Position Vector2
	Rotation float64 // radians
	Scale    Vector2
}

// NewTransform returns an identity transform (scale 1, no rotation, origin).
func NewTransform() Transform {
	return Transform{Scale: Vector2{X: 1, Y: 1}}
}

// Apply maps a point from this transform's local space into its parent's
// (or world's, if this is a global transform) space.
func (t Transform) Apply(p Vector2) Vector2 {
	sx, sy := p.X*t.Scale.X, p.Y*t.Scale.Y
	cos, sin := math.Cos(t.Rotation), math.Sin(t.Rotation)
	rx := sx*cos - sy*sin
	ry := sx*sin + sy*cos

	return Vector2{X: rx + t.Position.X, Y: ry + t.Position.Y}
}

// Unapply is the inverse of Apply: given a point in this transform's parent
// (or world) space, it returns the corresponding point in local space.
// This is what picking/collision use to test a world-space cursor or shape
// against a node's locally-defined Shape.
func (t Transform) Unapply(parentSpace Vector2) Vector2 {
	dx, dy := parentSpace.X-t.Position.X, parentSpace.Y-t.Position.Y
	cos, sin := math.Cos(-t.Rotation), math.Sin(-t.Rotation)
	rx := dx*cos - dy*sin
	ry := dx*sin + dy*cos

	sx, sy := 1.0, 1.0
	if t.Scale.X != 0 {
		sx = t.Scale.X
	}

	if t.Scale.Y != 0 {
		sy = t.Scale.Y
	}

	return Vector2{X: rx / sx, Y: ry / sy}
}

// Combine returns the global transform of a child given the child's local
// transform and this (the parent's) already-computed global transform.
// Note this is a simplified composition (rotation adds, scale multiplies
// component-wise) -- correct for the common case of uniform/no shear, which
// covers the vast majority of 2D games.
func (parent Transform) Combine(child Transform) Transform {
	return Transform{
		Position: parent.Apply(child.Position),
		Rotation: parent.Rotation + child.Rotation,
		Scale:    Vector2{X: parent.Scale.X * child.Scale.X, Y: parent.Scale.Y * child.Scale.Y},
	}
}
