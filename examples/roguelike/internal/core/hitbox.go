package core

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// KnockbackDecay is the per-frame decay of a knockback impulse, shared by every
// entity that carries one (players, enemies).
const KnockbackDecay = 0.85

// HitboxParams configures a Hitbox. It is a struct rather than a long argument
// list so a call site reads as named fields and a new knob doesn't churn every
// caller. Only Hit and Shape are really required; the rest have sane zero values
// (Life 0 = persistent, no Tint = invisible, not Server = inert).
type HitboxParams struct {
	Hit    Hit
	Shape  engine.Shape
	Layer  uint32
	Mask   uint32      // which hurtbox layers this box hits
	Life   float64     // > 0: transient, frees itself when it runs out; <= 0: persistent
	Radial bool        // knockback points outward from the box to each target (contact/AoE)
	Tint   color.Color // draw colour; nil = invisible logic region (contact boxes, hazards)
	Server bool        // authoritative copy resolves hits; a client-only visual passes false

	// Enabled, when set, is a live gate replacing the Server check: the box
	// participates and resolves only while it returns true. Lets a persistent box
	// owned by a networked entity follow that entity's authority AND its state
	// (e.g. an enemy's contact box: on only on the server, only while aggressive).
	Enabled func() bool

	// Z is how high off the ground the box is DRAWN (core.Elevation): a melee
	// swing renders at chest height, a hazard pool lies flat at 0. Like every
	// other Z in this game it is view-only -- the box's collision is always the
	// flat ground footprint of its Shape, wherever the art happens to sit.
	Z float64
}

// Hitbox is a reusable area that deals a Hit on contact: damage + knockback (+
// future effects, via Hit). Spawn one for a melee swing, a boss AoE burst, or a
// lingering hazard; attach a persistent one as a child for continuous contact
// damage. It is a Collidable but never a RigidBody, so PhysicsWorld never pushes
// anything with it -- it only detects and delivers.
type Hitbox struct {
	engine.BaseNode
	engine.CollisionState
	NetRole // authoritative copy resolves; a remote/visual copy stays out of the collision world

	p   HitboxParams
	img *ebiten.Image // lazily built from Shape+Tint on first Draw (never headless)
}

// NewHitbox builds a hitbox from p.
func NewHitbox(p HitboxParams) *Hitbox {
	h := engine.InitNode(&Hitbox{p: p})
	if p.Server {
		h.SetServer()
	}

	h.SetName("Hitbox")

	return h
}

// SetHit swaps the payload on a live (usually persistent) hitbox -- e.g. an enemy
// varying its contact damage between chasing and charging.
func (h *Hitbox) SetHit(hit Hit) { h.p.Hit = hit }

func (h *Hitbox) Shape() engine.Shape { return h.p.Shape }

// DebugShapeColor marks a Hitbox red in the F4 debug overlay.
func (h *Hitbox) DebugShapeColor() color.Color { return color.RGBA{R: 220, A: 255} }

// Layer/Mask collapse to 0 while inactive, so an inert copy is simply absent from
// the collision world -- no overlaps, nothing to resolve.
func (h *Hitbox) Layer() uint32 {
	if !h.active() {
		return 0
	}

	return h.p.Layer
}

func (h *Hitbox) Mask() uint32 {
	if !h.active() {
		return 0
	}

	return h.p.Mask
}

func (h *Hitbox) Update(dt float64) {
	if h.active() {
		h.resolve()
	}

	// Persistent boxes (Life <= 0) live and die with their owner; only a transient
	// box counts down and frees itself.
	if h.p.Life > 0 {
		h.p.Life -= dt
		if h.p.Life <= 0 {
			h.QueueFree()
		}
	}
}

func (h *Hitbox) Draw(screen *ebiten.Image) {
	if h.p.Tint == nil {
		return // invisible logic region
	}

	ab := h.p.Shape.AABB()

	if h.img == nil {
		h.img = ebiten.NewImage(int(ab.Max.X-ab.Min.X), int(ab.Max.Y-ab.Min.Y))
		h.img.Fill(h.p.Tint)
	}

	// Match Sprite.Draw: place the shape's local box, then the node's full world
	// transform, so during a camera DrawTree the box scales/rotates with the view.
	// Z is applied in LOCAL units, before the view scale, so the lift zooms with
	// everything else.
	gt := h.GlobalTransform()
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(ab.Min.X, ab.Min.Y-h.p.Z)
	op.GeoM.Scale(gt.Scale.X, gt.Scale.Y)
	op.GeoM.Rotate(gt.Rotation)
	op.GeoM.Translate(gt.Position.X, gt.Position.Y)
	screen.DrawImage(h.img, op)
}

// active reports whether this box detects and resolves this frame. Enabled wins
// when set (persistent boxes owned by an entity); otherwise it's the net role,
// so a client-side visual swing (Server=false) draws but never lands a hit.
func (h *Hitbox) active() bool {
	if h.p.Enabled != nil {
		return h.p.Enabled()
	}

	return h.IsServer()
}

// resolve delivers the Hit to every eligible target. A transient box hits each
// new overlap once (JustEntered); a persistent box re-checks everything it
// overlaps each frame (CollidingWith) and relies on the target's i-frames to
// dedupe -- which is how contact damage has always worked.
func (h *Hitbox) resolve() {
	targets := h.JustEntered()
	if h.p.Life <= 0 {
		targets = h.CollidingWith()
	}

	for _, c := range targets {
		if c == h.p.Hit.Source || c.Parent() == h.p.Hit.Source {
			continue // never hit the wielder or its own child hurtbox
		}

		t, ok := c.(Hittable)
		if !ok {
			continue
		}

		hit := h.p.Hit
		if h.p.Radial {
			dir := Normalize(c.GlobalTransform().Position.Sub(h.GlobalTransform().Position))
			hit.Knockback = dir.Scale(h.p.Hit.Knockback.Length())
		}

		t.TakeHit(hit)
	}
}
