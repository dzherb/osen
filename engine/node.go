package engine

import (
	"sync/atomic"

	"github.com/hajimehoshi/ebiten/v2"
)

type NodeID uint64

var nodeIDCounter uint64

func newNodeID() NodeID {
	return NodeID(atomic.AddUint64(&nodeIDCounter, 1))
}

// Node is the one abstraction everything in the tree shares. Concrete types
// (Sprite, a user-defined Player, ...) never implement it by hand: they embed
// BaseNode and override only the lifecycle hooks they need. setParent/base are
// unexported so embedding BaseNode is the only way to satisfy Node from another
// package -- which is exactly the intended extension point (see InitNode).
type Node interface {
	ID() NodeID
	// NetworkID is the node's identity on the wire, the same on the server and
	// every client for one logical node, so a snapshot can reference another node
	// (e.g. its parent) unambiguously across machines. ID stays a purely local
	// counter; NetworkID is the shared one. See BaseNode.NetworkID.
	NetworkID() NodeID
	SetNetworkID(NodeID)
	Name() string
	SetName(string)

	Parent() Node
	Children() []Node
	AddChild(child Node)
	QueueAddChild(child Node)
	RemoveChild(child Node)
	QueueFree()
	IsQueuedForFree() bool

	ZIndex() int
	SetZIndex(z int)

	// Transform returns a pointer to this node's *local* transform (relative
	// to its parent) so callers can read/mutate position/rotation/scale
	// directly -- e.g. `node.Transform().Position.X += 1`.
	Transform() *Transform
	// GlobalTransform returns the transform composed to the root, refreshed
	// once per frame (not recomputed per call). It holds world space for
	// logic/collision/picking; during a Camera's DrawTree it briefly holds
	// screen space, then is restored (see Engine.Draw).
	GlobalTransform() Transform

	// Lifecycle hooks, override in concrete node types. Ready is called
	// exactly once, the first time a node is updated after entering the
	// tree (children are guaranteed to exist by then). ExitTree is called
	// once, right before a freed node is detached -- and on every descendant
	// of a freed node too, children before parents.
	Ready()
	Update(dt float64)
	Draw(screen *ebiten.Image)
	ExitTree()

	// UpdateTree/DrawTree implement the generic traversal (z-sort, dt
	// propagation, deferred free). They are implemented once in BaseNode
	// and should not be overridden.
	UpdateTree(dt float64)
	DrawTree(screen *ebiten.Image)

	setParent(p Node)
	base() *BaseNode
}

// BaseNode is embedded by every concrete node type. It owns identity,
// tree links, the local transform, and z-index -- the things every node
// needs regardless of what gameplay data it carries. Gameplay-specific
// fields live as ordinary typed fields on the concrete struct (see
// examples/showcase Player.HP), never behind `any`.
type BaseNode struct {
	self Node // see InitNode: enables BaseNode methods to call the *overridden* hooks

	id     NodeID
	netID  NodeID // shared cross-machine id; 0 until set (then NetworkID falls back to id)
	name   string
	parent Node

	children        []Node
	pendingChildren []Node // QueueAddChild defers attach until the post-update sweep
	zIndex          int
	zDirty          bool

	transform   Transform
	globalCache Transform

	queuedFree  bool
	readyCalled bool
}

// InitNode wires up a freshly constructed node: assigns an ID, an identity
// transform, and -- critically -- records the node's own interface value in
// self, so BaseNode's traversal can dispatch to the concrete type's overridden
// Ready/Update/Draw/ExitTree. Embedding alone can't do this in Go: a method
// called from within BaseNode resolves to BaseNode's version, never an override.
//
// Every constructor must call this exactly once, e.g.:
//
//	func NewSprite(img *ebiten.Image) *Sprite {
//	    return InitNode(&Sprite{Image: img})
//	}
func InitNode[T Node](n T) T {
	b := n.base()
	b.self = n
	b.id = newNodeID()
	b.transform = NewTransform()
	b.globalCache = b.transform

	return n
}

func (b *BaseNode) ID() NodeID { return b.id }

// NetworkID is the wire identity: the local ID on the authoritative side (the
// server is the source of truth) and, on a client, the server's id stamped onto
// the rebuilt node via SetNetworkID -- so both ends name the node the same way.
func (b *BaseNode) NetworkID() NodeID {
	if b.netID != 0 {
		return b.netID
	}

	return b.id
}

func (b *BaseNode) SetNetworkID(id NodeID) { b.netID = id }

func (b *BaseNode) Name() string     { return b.name }
func (b *BaseNode) SetName(n string) { b.name = n }
func (b *BaseNode) Parent() Node     { return b.parent }
func (b *BaseNode) Children() []Node { return b.children }

func (b *BaseNode) Transform() *Transform      { return &b.transform }
func (b *BaseNode) GlobalTransform() Transform { return b.globalCache }

func (b *BaseNode) ZIndex() int { return b.zIndex }
func (b *BaseNode) SetZIndex(z int) {
	if b.zIndex == z {
		return
	}

	b.zIndex = z
	if b.parent != nil {
		b.parent.base().zDirty = true
	}
}

func (b *BaseNode) IsQueuedForFree() bool { return b.queuedFree }
func (b *BaseNode) QueueFree()            { b.queuedFree = true }

// AddChild attaches child under this node. Safe from a node's own Ready/Update
// (adding to its own children); don't add to a node whose children are
// currently being iterated -- e.g. from a sibling's Update mid-traversal.
func (b *BaseNode) AddChild(child Node) {
	child.setParent(b.self)
	b.children = append(b.children, child)
	b.zDirty = true
}

// QueueAddChild defers attaching child until the end of the current update pass
// (flushed right after the QueueFree sweep, before the next frame) -- the
// add-side mirror of QueueFree. Use it when adding from inside the update
// traversal, e.g. one node spawning another under a parent whose children are
// mid-iteration, where mutating the live slice is fragile. The child enters the
// tree after the pass, so its Ready runs next frame. Outside the update loop
// (scene construction), AddChild is simpler and immediate.
func (b *BaseNode) QueueAddChild(child Node) {
	b.pendingChildren = append(b.pendingChildren, child)
}

func (b *BaseNode) RemoveChild(child Node) {
	for i, c := range b.children {
		if c.ID() == child.ID() {
			b.children = append(b.children[:i], b.children[i+1:]...)

			child.setParent(nil)

			return
		}
	}
}

// Default no-op lifecycle hooks. Concrete types override only what they need,
// the way Godot's virtual methods default to doing nothing.
func (b *BaseNode) Ready()                    {}
func (b *BaseNode) Update(dt float64)         {}
func (b *BaseNode) Draw(screen *ebiten.Image) {}
func (b *BaseNode) ExitTree()                 {}

func (b *BaseNode) base() *BaseNode  { return b }
func (b *BaseNode) setParent(p Node) { b.parent = p }

// Group is a plain, drawable-nothing container node -- useful for organizing
// the tree (a level's root, a "UI" bucket, ...) without writing a new type.
type Group struct {
	BaseNode
}

func NewGroup() *Group {
	return InitNode(&Group{})
}
