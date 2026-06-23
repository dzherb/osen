package engine

// HoverState is an embeddable mixin giving poll-style hover/press queries --
// like checking ebiten.IsKeyPressed from Update, not a callback interface.
// CollisionShape already embeds it, so the common case (attach a CollisionShape
// hitbox child) gets these for free, read off the hitbox:
//
//	if hitbox.IsHovered() { ... }
//	if hitbox.JustPressed() { ... }
//
// HoverEntered/HoverExited/JustPressed/JustReleased give callback-style
// "exactly once" semantics as a query.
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

// setHovered/setPressed are called only by PickingSystem, which owns the
// z-ordered hit-test. Nodes only read the Is.../Just... queries above.
func (h *HoverState) setHovered(v bool) { h.wasHovered = h.hovered; h.hovered = v }
func (h *HoverState) setPressed(v bool) { h.wasPressed = h.pressed; h.pressed = v }

// hoverSetter is satisfied by anything embedding HoverState; it's how
// PickingSystem updates state without knowing the concrete node type.
type hoverSetter interface {
	setHovered(bool)
	setPressed(bool)
}

// PickingSystem runs once per frame from Engine.Update (not per node), so only
// the topmost node under the cursor wins. It never calls back into a node; it
// writes the HoverState a node embedded, which the node polls from its Update.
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

// walkTopToBottom visits children before their parent, and highest z-index
// first within a parent -- the reverse of draw order, so the topmost thing
// under the cursor is hit first (children sort ascending by z-index, see
// tree.go). visit returns false to abort the whole walk on the first hit.
// Ordering is sibling-local: it does not impose one global order across
// unrelated branches.
func walkTopToBottom(n Node, visit func(Node) bool) bool {
	children := n.Children()
	for i := len(children) - 1; i >= 0; i-- {
		if !walkTopToBottom(children[i], visit) {
			return false
		}
	}

	return visit(n)
}
