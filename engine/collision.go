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

// applyCollisionFrame is unexported: only CollisionWorld calls it, once per
// Step, replacing the whole snapshot wholesale -- which is what makes
// JustEntered/JustExited naturally apply for exactly the one frame the
// transition happened on, with no separate "clear" step to remember.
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

	Sh        Shape
	layerBits uint32
	maskBits  uint32
}

func NewCollisionShape(shape Shape) *CollisionShape {
	return InitNode(&CollisionShape{Sh: shape, layerBits: 1, maskBits: maskAll})
}

func (c *CollisionShape) Shape() Shape  { return c.Sh }
func (c *CollisionShape) Layer() uint32 { return c.layerBits }
func (c *CollisionShape) Mask() uint32  { return c.maskBits }

func (c *CollisionShape) SetLayer(l uint32) { c.layerBits = l }
func (c *CollisionShape) SetMask(m uint32)  { c.maskBits = m }

// worldAABB transforms a shape's local AABB corners by the node's global
// transform and returns the bounding box of the result, so rotation doesn't
// produce an incorrect (too-small) box.
func worldAABB(c Collidable) Rect {
	local := c.Shape().AABB()
	gt := c.GlobalTransform()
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

// collectExited finds pairs that were active last frame but not this frame
// and notifies only the surviving body if one was removed from the tree.
func collectExited(
	bodies map[NodeID]Collidable,
	active, seen map[collisionPair]bool,
) map[NodeID]map[NodeID]Collidable {
	exited := make(map[NodeID]map[NodeID]Collidable)

	for pair := range active {
		if seen[pair] {
			continue
		}

		a, okA := bodies[pair.a]
		b, okB := bodies[pair.b]

		switch {
		case okA && okB:
			// Both still in the tree -- they simply moved apart.
			recordBoth(exited, a, b)
		case okA:
			// b was removed; notify a.
			if exited[a.ID()] == nil {
				exited[a.ID()] = make(map[NodeID]Collidable)
			}
		case okB:
			// a was removed; notify b.
			if exited[b.ID()] == nil {
				exited[b.ID()] = make(map[NodeID]Collidable)
			}
		}
	}

	return exited
}

// collectCollidables walks the tree and appends every Collidable it finds.
// A node can be both a container and a Collidable -- both roles are handled:
// it is added to the list AND its children are visited.
func collectCollidables(n Node, out map[NodeID]Collidable) {
	if c, ok := n.(Collidable); ok {
		out[c.ID()] = c
	}

	for _, child := range n.Children() {
		collectCollidables(child, out)
	}
}

type collisionPair struct{ a, b NodeID }

// CollisionWorld detects overlaps between Collidable nodes in the tree.
//
// Like PickingSystem, it receives the scene root each Step and walks the tree
// itself -- no Register/Unregister needed. A CollisionShape participates in
// collision as long as it is attached to the tree, and stops the moment it
// is removed. Nothing to remember, nothing to leak.
//
// Step never calls back into a node -- it only writes a fresh per-node
// CollisionState snapshot (current/entered/exited), which nodes poll from
// their own Update, the same way HoverState and ebiten.IsKeyPressed work.
type CollisionWorld struct {
	active map[collisionPair]bool
}

func NewCollisionWorld() *CollisionWorld {
	return &CollisionWorld{active: make(map[collisionPair]bool)}
}

func (w *CollisionWorld) Step(root Node) {
	// Collect all Collidables from the live tree in a single walk.
	// Rebuilt every frame -- symmetrical with PickingSystem, no persistent
	// registry to keep in sync with the tree.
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

// findOverlaps runs the broad-phase pair sweep, returning which pairs are
// currently overlapping (seen) and which newly entered vs. last frame.
func (w *CollisionWorld) findOverlaps(
	bodies map[NodeID]Collidable,
	ids []NodeID,
) (seen map[collisionPair]bool, current, entered map[NodeID]map[NodeID]Collidable) {
	seen = make(map[collisionPair]bool)
	current = make(map[NodeID]map[NodeID]Collidable)
	entered = make(map[NodeID]map[NodeID]Collidable)

	for i, aID := range ids {
		a := bodies[aID]
		aBox := worldAABB(a)

		for _, bID := range ids[i+1:] {
			b := bodies[bID]
			if a.Layer()&b.Mask() == 0 && b.Layer()&a.Mask() == 0 {
				continue
			}

			if !aBox.Intersects(worldAABB(b)) {
				continue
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
