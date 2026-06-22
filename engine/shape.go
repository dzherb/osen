package engine

// Rect is an axis-aligned box, used both as a concrete Shape and as the
// computed world-space AABB of any shape (for broad-phase collision).
type Rect struct {
	Min, Max Vector2
}

func (r Rect) Intersects(o Rect) bool {
	return r.Min.X <= o.Max.X && r.Max.X >= o.Min.X &&
		r.Min.Y <= o.Max.Y && r.Max.Y >= o.Min.Y
}

// Shape is deliberately small: just enough for picking (Contains) and
// broad-phase collision (AABB). It is a capability a node can optionally
// have (via CollisionShape), not something every node carries.
type Shape interface {
	// AABB returns the bounding box in the shape's own local space.
	AABB() Rect
	// Contains reports whether a point given in the shape's local space
	// (i.e. already un-transformed from world space) lies inside it.
	Contains(local Vector2) bool
}

// RectShape is centered on the local origin -- this matches Sprite, which
// also pivots around its own local origin (see sprite.go), so a hitbox and
// its visual line up without extra offset bookkeeping.
type RectShape struct {
	HalfWidth, HalfHeight float64
}

func (s RectShape) AABB() Rect {
	return Rect{
		Min: Vector2{X: -s.HalfWidth, Y: -s.HalfHeight},
		Max: Vector2{X: s.HalfWidth, Y: s.HalfHeight},
	}
}

func (s RectShape) Contains(local Vector2) bool {
	return local.X >= -s.HalfWidth && local.X <= s.HalfWidth &&
		local.Y >= -s.HalfHeight && local.Y <= s.HalfHeight
}

type CircleShape struct {
	Radius float64
}

func (s CircleShape) AABB() Rect {
	return Rect{Min: Vector2{X: -s.Radius, Y: -s.Radius}, Max: Vector2{X: s.Radius, Y: s.Radius}}
}

func (s CircleShape) Contains(local Vector2) bool {
	return local.X*local.X+local.Y*local.Y <= s.Radius*s.Radius
}
