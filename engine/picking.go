package engine

// HoverState is an embeddable mixin that gives a Collidable poll-style hover
// and press queries -- symmetric with checking ebiten.IsKeyPressed(...)
// from inside Update, instead of requiring a callback interface to be
// implemented. Embed it in any node that wants this:
//
//	type Button struct {
//	    BaseNode
//	    HoverState
//	    hitbox *CollisionShape
//	}
//
// CollisionShape already embeds it, so the common case -- attach a
// CollisionShape as a hitbox child -- gets hover queries for free, read
// directly off the hitbox from wherever you already have a reference to it:
//
//	if hitbox.IsHovered() { ... }
//	if hitbox.JustPressed() { ... }
//
// HoverEntered/HoverExited/JustPressed/JustReleased give the same "exactly
// once" semantics a callback would, just expressed as a query.
type HoverState struct {
	hovered, wasHovered bool
	pressed, wasPressed bool
}

func (h *HoverState) IsHovered() bool    { return h.hovered }
func (h *HoverState) IsPressed() bool    { return h.pressed }
func (h *HoverState) HoverEntered() bool { return h.hovered && !h.wasHovered }
func (h *HoverState) HoverExited() bool  { return !h.hovered && h.wasHovered }
func (h *HoverState) JustPressed() bool  { return h.pressed && !h.wasPressed }
func (h *HoverState) JustReleased() bool { return !h.pressed && h.wasPressed }

// setHovered/setPressed are unexported: only PickingSystem calls these
// (it owns the z-ordered hit-testing that decides who's actually on top).
// Nodes never call these themselves, only the Is.../Just... queries above.
func (h *HoverState) setHovered(v bool) { h.wasHovered = h.hovered; h.hovered = v }
func (h *HoverState) setPressed(v bool) { h.wasPressed = h.pressed; h.pressed = v }

// hoverSetter is satisfied by anything embedding HoverState; it's how
// PickingSystem updates state without knowing the concrete node type.
type hoverSetter interface {
	setHovered(bool)
	setPressed(bool)
}

// PickingSystem runs once per frame from Engine.Update, not from inside any
// individual node's Update -- this is what lets the topmost node win and
// stops nodes underneath it from also reporting themselves as hovered. It
// never calls back into a node; it only updates the HoverState a node opted
// into by embedding, which the node then polls from its own Update.
type PickingSystem struct {
	hovered Collidable
}

func NewPickingSystem() *PickingSystem { return &PickingSystem{} }

func (p *PickingSystem) Update(root Node, cursorWorld Vector2, mouseDown bool) {
	var hit Collidable

	walkTopToBottom(root, func(n Node) bool {
		c, ok := n.(Collidable)
		if !ok {
			return true
		}

		local := c.GlobalTransform().Unapply(cursorWorld)
		if c.Shape().Contains(local) {
			hit = c

			return false // found the topmost match, stop the whole walk
		}

		return true
	})

	if hit != p.hovered {
		if hs, ok := p.hovered.(hoverSetter); ok {
			hs.setHovered(false)
			hs.setPressed(false) // moving off mid-press shouldn't leave it stuck "pressed"
		}

		p.hovered = hit

		if hs, ok := p.hovered.(hoverSetter); ok {
			hs.setHovered(true)
		}
	}

	if p.hovered != nil {
		if hs, ok := p.hovered.(hoverSetter); ok {
			hs.setPressed(mouseDown)
		}
	}
}

func (p *PickingSystem) Hovered() Collidable { return p.hovered }

// walkTopToBottom visits a node's children before the node itself, and
// within a node's children, highest z-index first -- the same order things
// are visually layered in (a node draws itself, then its children on top of
// it; children are kept sorted ascending by z-index, see tree.go). The
// visit func returns false to abort the entire walk once a hit is found.
// This is sibling-local z-ordering -- it does not establish a single global
// order across unrelated branches of the tree (see CHANGES.md/README for
// when that distinction matters).
func walkTopToBottom(n Node, visit func(Node) bool) bool {
	children := n.Children()
	for i := len(children) - 1; i >= 0; i-- {
		if !walkTopToBottom(children[i], visit) {
			return false
		}
	}

	return visit(n)
}
