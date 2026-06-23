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

// Node is the one abstraction everything in the tree shares -- every game
// object is a Node. Concrete types (Sprite, a user-defined Player, ...) never
// implement this by hand: they embed BaseNode, which provides every method
// here, and override only the lifecycle hooks they care about
// (Ready/Update/Draw/ExitTree).
//
// setParent and base are unexported on purpose: the only way to satisfy this
// interface from outside this package is to embed BaseNode, which is exactly
// the intended extension point (see InitNode and examples/basic).
type Node interface {
	ID() NodeID
	Name() string
	SetName(string)

	Parent() Node
	Children() []Node
	AddChild(child Node)
	RemoveChild(child Node)
	QueueFree()
	IsQueuedForFree() bool

	ZIndex() int
	SetZIndex(z int)

	// Transform returns a pointer to this node's *local* transform (relative
	// to its parent) so callers can read/mutate position/rotation/scale
	// directly -- e.g. `node.Transform().Position.X += 1`.
	Transform() *Transform
	// GlobalTransform returns the transform composed all the way to the
	// root. It is refreshed once per frame during UpdateTree, in a single
	// top-down pass, not recomputed on every call. It holds world-space
	// coordinates for logic/collision/picking; while a Camera's DrawTree runs
	// it momentarily holds screen space, then is restored (see Engine.Draw).
	GlobalTransform() Transform

	// Lifecycle hooks, override in concrete node types. Ready is called
	// exactly once, the first time a node is updated after entering the
	// tree (children are guaranteed to exist by then). ExitTree is called
	// once, right before a freed node is detached.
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
// examples/basic Player.HP), never behind `any`.
type BaseNode struct {
	self Node // see InitNode: enables BaseNode methods to call the *overridden* hooks

	id     NodeID
	name   string
	parent Node

	children []Node
	zIndex   int
	zDirty   bool

	transform   Transform
	globalCache Transform

	queuedFree  bool
	readyCalled bool
}

// InitNode wires up a freshly constructed node: assigns it an ID, sets an
// identity transform, and -- critically -- records the node's own interface
// value so BaseNode's traversal code can dispatch to the *concrete* type's
// overridden Ready/Update/Draw/ExitTree (plain embedding alone can't do
// this in Go: a method called from within BaseNode always resolves to
// BaseNode's own version, never a subtype's override).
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

func (b *BaseNode) ID() NodeID       { return b.id }
func (b *BaseNode) Name() string     { return b.name }
func (b *BaseNode) SetName(n string) { b.name = n }
func (b *BaseNode) Parent() Node     { return b.parent }
func (b *BaseNode) Children() []Node { return b.children }

func (b *BaseNode) Transform() *Transform      { return &b.transform }
func (b *BaseNode) GlobalTransform() Transform { return b.globalCache }

func (b *BaseNode) ZIndex() int { return b.zIndex }
func (b *BaseNode) SetZIndex(z int) {
	b.zIndex = z
	if b.parent != nil {
		b.parent.base().zDirty = true
	}
}

func (b *BaseNode) IsQueuedForFree() bool { return b.queuedFree }
func (b *BaseNode) QueueFree()            { b.queuedFree = true }

// AddChild attaches child under this node. Avoid calling this while this
// node's own UpdateTree is iterating its children list (i.e. don't add
// children from inside a sibling's Update) -- prefer QueueFree/defer for
// any tree mutation that happens mid-traversal; AddChild itself is safe to
// call from a node's own Ready/Update on *its own* children.
func (b *BaseNode) AddChild(child Node) {
	child.setParent(b.self)
	b.children = append(b.children, child)
	b.zDirty = true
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
