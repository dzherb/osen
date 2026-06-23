package engine

import "math"

// Narrow-phase overlap: the exact shape test run only after two AABBs already
// overlap (broad phase, see CollisionWorld.findOverlaps). Without it the world
// reports a collision whenever bounding boxes touch -- so two circles "hit" in
// the empty corners of their boxes, and a rotated RectShape hits inside the
// slack of its enlarged AABB. This closes that gap with one SAT path.

// satShape is the world-space proxy a Collidable is reduced to: a circle
// (center+radius) or a convex polygon (its transformed AABB corners). A
// CircleShape becomes a circle; every other shape becomes the four corners of
// its local AABB pushed through the global transform -- which is the exact box
// for RectShape (rotation included, since the corners rotate) and a tight OBB
// for any custom shape.
type satShape struct {
	circle bool
	center Vector2    // circle center (circle only)
	radius float64    // circle radius (circle only)
	pts    [4]Vector2 // polygon corners (polygon only)
}

// toSAT reduces a Collidable to its world-space proxy.
//
// ponytail: a circle uses radius * |scale.X|, i.e. it assumes uniform scale; a
// non-uniformly scaled circle is really an ellipse -- add that only if a game
// ever scales a circle collider unevenly.
func toSAT(c Collidable) satShape {
	gt := c.GlobalTransform()

	if circ, ok := c.Shape().(CircleShape); ok {
		return satShape{
			circle: true,
			center: gt.Position, // the local origin maps to the node's world position
			radius: circ.Radius * math.Abs(gt.Scale.X),
		}
	}

	aabb := c.Shape().AABB()

	return satShape{pts: [4]Vector2{
		gt.Apply(Vector2{X: aabb.Min.X, Y: aabb.Min.Y}),
		gt.Apply(Vector2{X: aabb.Max.X, Y: aabb.Min.Y}),
		gt.Apply(Vector2{X: aabb.Max.X, Y: aabb.Max.Y}),
		gt.Apply(Vector2{X: aabb.Min.X, Y: aabb.Max.Y}),
	}}
}

// satOverlap reports whether two world-space proxies actually intersect.
func satOverlap(a, b satShape) bool {
	switch {
	case a.circle && b.circle:
		d := a.center.Sub(b.center)
		rsum := a.radius + b.radius

		return dot(d, d) <= rsum*rsum
	case a.circle:
		return circlePolyOverlap(a, b.pts)
	case b.circle:
		return circlePolyOverlap(b, a.pts)
	default:
		return polyPolyOverlap(a.pts, b.pts)
	}
}

// polyPolyOverlap is SAT over both polygons' edge normals: they overlap unless
// some axis separates them. Axes need not be normalized for a min/max gap test.
func polyPolyOverlap(a, b [4]Vector2) bool {
	return !hasSeparatingAxis(a, b, a) && !hasSeparatingAxis(a, b, b)
}

// hasSeparatingAxis reports whether any edge normal of `from` separates a and b.
func hasSeparatingAxis(a, b, from [4]Vector2) bool {
	for i := range from {
		edge := from[(i+1)%len(from)].Sub(from[i])
		axis := Vector2{X: -edge.Y, Y: edge.X} // perpendicular to the edge = its normal

		aLo, aHi := projectPoly(a, axis)
		bLo, bHi := projectPoly(b, axis)

		if aHi < bLo || bHi < aLo {
			return true
		}
	}

	return false
}

// circlePolyOverlap is SAT for a circle vs a convex polygon: test the polygon's
// edge normals plus the axis from the circle center to its nearest vertex (the
// case that catches a circle poking past a corner). Axes are normalized here
// because the circle projects as center·axis ± radius.
func circlePolyOverlap(c satShape, poly [4]Vector2) bool {
	axes := make([]Vector2, 0, len(poly)+1)
	for i := range poly {
		edge := poly[(i+1)%len(poly)].Sub(poly[i])
		axes = append(axes, normalize(Vector2{X: -edge.Y, Y: edge.X}))
	}

	axes = append(axes, normalize(c.center.Sub(nearestVertex(poly, c.center))))

	for _, axis := range axes {
		lo, hi := projectPoly(poly, axis)
		cDot := dot(c.center, axis)

		if hi < cDot-c.radius || cDot+c.radius < lo {
			return false // a separating axis: no overlap
		}
	}

	return true
}

// projectPoly returns the [lo, hi] extent of the polygon projected onto axis.
func projectPoly(pts [4]Vector2, axis Vector2) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)

	for _, p := range pts {
		d := dot(p, axis)
		lo = math.Min(lo, d)
		hi = math.Max(hi, d)
	}

	return lo, hi
}

// nearestVertex returns the polygon vertex closest to p.
func nearestVertex(pts [4]Vector2, p Vector2) Vector2 {
	best := pts[0]
	bestSq := math.Inf(1)

	for _, v := range pts {
		if sq := dot(v.Sub(p), v.Sub(p)); sq < bestSq {
			bestSq = sq
			best = v
		}
	}

	return best
}

func dot(a, b Vector2) float64 { return a.X*b.X + a.Y*b.Y }

func normalize(v Vector2) Vector2 {
	l := math.Hypot(v.X, v.Y)
	if l == 0 {
		return Vector2{}
	}

	return Vector2{X: v.X / l, Y: v.Y / l}
}
