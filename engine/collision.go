package engine

import "sort"

// maskAll is the default collision mask: responds to every layer.
const maskAll = 0xFFFFFFFF

// Collidable is an optional capability, not a field every node carries
// (mirrors how Godot uses a separate CollisionShape2D node rather than
// putting a shape on every Node2D).
type Collidable interface {
	Node
	Shape() Shape
	Layer() uint32
	Mask() uint32
}

// collisionLayers is the shared layer/mask filtering for Collidables: Layer is
// which layers a node sits on, Mask is which it reacts to. Embedded (unexported)
// by Body and CollisionShape so the four accessors live in one place; both
// constructors seed it with layer 1, mask maskAll.
type collisionLayers struct {
	layer, mask uint32
}

func (c *collisionLayers) Layer() uint32     { return c.layer }
func (c *collisionLayers) Mask() uint32      { return c.mask }
func (c *collisionLayers) SetLayer(l uint32) { c.layer = l }
func (c *collisionLayers) SetMask(m uint32)  { c.mask = m }

// CollisionState is an embeddable mixin giving poll-style queries about what
// a Collidable currently overlaps -- symmetric with HoverState and with
// checking ebiten.IsKeyPressed(...): read it from inside your own Update,
// nothing to assign or implement outside it.
//
//	if hitbox.IsColliding() { ... }
//	for _, other := range hitbox.JustEntered() { ... } // fires once per new overlap
//	for _, other := range hitbox.JustExited()  { ... } // fires once per ended overlap
type CollisionState struct {
	current map[NodeID]Collidable
	entered map[NodeID]Collidable
	exited  map[NodeID]Collidable
}

func (c *CollisionState) IsColliding() bool           { return len(c.current) > 0 }
func (c *CollisionState) CollidingWith() []Collidable { return mapToSlice(c.current) }
func (c *CollisionState) JustEntered() []Collidable   { return mapToSlice(c.entered) }
func (c *CollisionState) JustExited() []Collidable    { return mapToSlice(c.exited) }

func mapToSlice(m map[NodeID]Collidable) []Collidable {
	if len(m) == 0 {
		return nil
	}

	out := make([]Collidable, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}

	return out
}

// applyCollisionFrame is called only by CollisionWorld, once per Step. It
// replaces the whole snapshot wholesale, so JustEntered/JustExited fire for
// exactly the one frame the transition happened on -- no separate clear step.
func (c *CollisionState) applyCollisionFrame(current, entered, exited map[NodeID]Collidable) {
	c.current = current
	c.entered = entered
	c.exited = exited
}

type collisionStateSetter interface {
	applyCollisionFrame(current, entered, exited map[NodeID]Collidable)
}

// CollisionShape is a child node carrying just a shape + collision filtering
// bits. Attaching it as a child (rather than a field on the parent) means it
// gets the parent's transform for free through the normal tree machinery,
// can be repositioned/resized independently of the visual, and a node can
// have more than one of them.
type CollisionShape struct {
	BaseNode
	HoverState
	CollisionState
	collisionLayers

	Sh Shape
}

func NewCollisionShape(shape Shape) *CollisionShape {
	return InitNode(
		&CollisionShape{Sh: shape, collisionLayers: collisionLayers{layer: 1, mask: maskAll}},
	)
}

func (c *CollisionShape) Shape() Shape { return c.Sh }

// worldAABB transforms a shape's local AABB corners by the node's global
// transform and returns the bounding box of the result, so rotation doesn't
// produce an incorrect (too-small) box.
func worldAABB(c Collidable) Rect {
	return transformedAABB(c.Shape().AABB(), c.GlobalTransform())
}

// transformedAABB maps a shape's local AABB through gt and returns the bounding
// box of the result (so rotation doesn't produce a too-small box). Split out so a
// caller with a not-yet-swept transform -- client-side prediction, before
// refreshTransforms -- can box a body from its local Transform rather than the
// stale globalCache (see ResolveStatic).
func transformedAABB(local Rect, gt Transform) Rect {
	corners := [4]Vector2{
		{X: local.Min.X, Y: local.Min.Y},
		{X: local.Max.X, Y: local.Min.Y},
		{X: local.Max.X, Y: local.Max.Y},
		{X: local.Min.X, Y: local.Max.Y},
	}
	p0 := gt.Apply(corners[0])
	minP, maxP := p0, p0

	for _, cn := range corners[1:] {
		p := gt.Apply(cn)

		if p.X < minP.X {
			minP.X = p.X
		}

		if p.Y < minP.Y {
			minP.Y = p.Y
		}

		if p.X > maxP.X {
			maxP.X = p.X
		}

		if p.Y > maxP.Y {
			maxP.Y = p.Y
		}
	}

	return Rect{Min: minP, Max: maxP}
}

// recordBoth records a mutual overlap entry for a and b in the given store.
func recordBoth(store map[NodeID]map[NodeID]Collidable, a, b Collidable) {
	if store[a.ID()] == nil {
		store[a.ID()] = make(map[NodeID]Collidable)
	}

	store[a.ID()][b.ID()] = b

	if store[b.ID()] == nil {
		store[b.ID()] = make(map[NodeID]Collidable)
	}

	store[b.ID()][a.ID()] = a
}

// sortedIDs returns a sorted slice of IDs from bodies for deterministic ordering.
func sortedIDs(bodies map[NodeID]Collidable) []NodeID {
	ids := make([]NodeID, 0, len(bodies))
	for id := range bodies {
		ids = append(ids, id)
	}

	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	return ids
}

// collectExited finds pairs that overlapped last frame but not this one and
// records the end-of-overlap for both nodes. A pair where one node left the
// tree is skipped: it is gone from bodies, so there is nothing to hand back --
// JustExited only reports overlaps that ended while both nodes were present.
func collectExited(
	bodies map[NodeID]Collidable,
	active, seen map[collisionPair]bool,
) map[NodeID]map[NodeID]Collidable {
	exited := make(map[NodeID]map[NodeID]Collidable)

	for pair := range active {
		if seen[pair] {
			continue
		}

		if a, okA := bodies[pair.a]; okA {
			if b, okB := bodies[pair.b]; okB {
				recordBoth(exited, a, b)
			}
		}
	}

	return exited
}

// collectCollidables walks the tree and appends every Collidable it finds.
// A node can be both a container and a Collidable -- both roles are handled:
// it is added to the list AND its children are visited.
func collectCollidables(n Node, out map[NodeID]Collidable) {
	walk(n, func(n Node) {
		if c, ok := n.(Collidable); ok {
			out[c.ID()] = c
		}
	})
}

type collisionPair struct{ a, b NodeID }

// CollisionWorld detects overlaps between Collidable nodes in the tree. Like
// PickingSystem it walks the tree fresh each Step -- no Register/Unregister, a
// node participates exactly as long as it is attached. Step never calls back
// into a node; it writes a per-node CollisionState snapshot the node polls from
// its own Update, the same way HoverState and ebiten.IsKeyPressed work.
type CollisionWorld struct {
	active map[collisionPair]bool
}

func NewCollisionWorld() *CollisionWorld {
	return &CollisionWorld{active: make(map[collisionPair]bool)}
}

func (w *CollisionWorld) Step(root Node) {
	bodies := make(map[NodeID]Collidable)
	collectCollidables(root, bodies)

	ids := sortedIDs(bodies)
	seen, current, entered := w.findOverlaps(bodies, ids)
	exited := collectExited(bodies, w.active, seen)

	w.active = seen

	for id, body := range bodies {
		if cs, ok := body.(collisionStateSetter); ok {
			cs.applyCollisionFrame(current[id], entered[id], exited[id])
		}
	}
}

// findOverlaps runs the pair sweep -- AABB broad phase then SAT narrow phase --
// returning which pairs are currently overlapping (seen) and which newly
// entered vs. last frame.
func (w *CollisionWorld) findOverlaps(
	bodies map[NodeID]Collidable,
	ids []NodeID,
) (seen map[collisionPair]bool, current, entered map[NodeID]map[NodeID]Collidable) {
	seen = make(map[collisionPair]bool)
	current = make(map[NodeID]map[NodeID]Collidable)
	entered = make(map[NodeID]map[NodeID]Collidable)

	// Transform each AABB and SAT proxy once (globalCache is frozen for the
	// whole Step), not per pair -- O(n) trig instead of O(n^2).
	boxes := make([]Rect, len(ids))
	sats := make([]satShape, len(ids))

	for i, id := range ids {
		boxes[i] = worldAABB(bodies[id])
		sats[i] = toSAT(bodies[id])
	}

	for i, aID := range ids {
		a := bodies[aID]

		for j := i + 1; j < len(ids); j++ {
			bID := ids[j]
			b := bodies[bID]

			if a.Layer()&b.Mask() == 0 && b.Layer()&a.Mask() == 0 {
				continue
			}

			if !boxes[i].Intersects(boxes[j]) {
				continue // broad phase: AABBs miss, can't touch
			}

			if !satOverlap(sats[i], sats[j]) {
				continue // narrow phase: AABBs overlap but the shapes don't
			}

			pair := collisionPair{aID, bID}
			seen[pair] = true

			recordBoth(current, a, b)

			if !w.active[pair] {
				recordBoth(entered, a, b)
			}
		}
	}

	return seen, current, entered
}
