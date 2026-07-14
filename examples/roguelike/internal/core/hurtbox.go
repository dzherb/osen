package core

import (
	"image/color"

	"osen/engine"
)

// Hurtbox is the mirror of Hitbox: a detect-only collision region that receives
// a Hit and routes it to its owner. Use one when an entity's hit area differs
// from its physics body -- a boss with separate weak points, or anything whose
// hittable footprint isn't the one the physics uses. An entity whose body
// already IS its hit area can just implement Hittable directly and skip it.
//
// Bodies do NOT reshape or reposition a hurtbox to fake height: it is the same
// flat ground footprint as the body (see the ground-origin rule in elevation.go).
// Height is a drawing concern, and a hurtbox draws nothing.
//
// A Hurtbox is itself a Hittable, so a Hitbox delivers to it exactly like any
// other target and never needs to know a Hurtbox is in play -- TakeHit forwards
// to the real owner.
type Hurtbox struct {
	engine.BaseNode
	engine.CollisionState

	target Hittable
	shape  engine.Shape
	layer  uint32
	active func() bool // false => box leaves collision; nil => always on
}

// NewHurtbox builds a hit region on the given layer that routes hits to target.
// active gates participation: while it returns false (dead, or invulnerable) the
// box drops out of the collision world entirely, so nothing overlaps it and no
// hit can land -- that IS the i-frame implementation for owners with a long
// enough window (see the note on Layer). Pass nil for always-on.
func NewHurtbox(target Hittable, shape engine.Shape, layer uint32, active func() bool) *Hurtbox {
	h := engine.InitNode(&Hurtbox{
		target: target,
		shape:  shape,
		layer:  layer,
		active: active,
	})
	h.SetName("Hurtbox")

	return h
}

func (h *Hurtbox) Shape() engine.Shape { return h.shape }
func (h *Hurtbox) Mask() uint32        { return 0 } // detect-only: it is hit, it never hits

// DebugShapeColor marks a Hurtbox green in the F4 debug overlay.
func (h *Hurtbox) DebugShapeColor() color.Color { return color.RGBA{G: 220, A: 255} }

// Layer drops to 0 when inactive, so an invulnerable or dead owner is simply
// absent from the collision world. Zeroing the layer during i-frames is only
// safe when the window outlasts any transient hitbox overlapping it (otherwise
// the box winks back in mid-swing and JustEntered fires a second time). The
// player (1s i-frames) uses it; enemies (0.05s) keep the Health gate instead and
// only zero on death.
func (h *Hurtbox) Layer() uint32 {
	if h.active != nil && !h.active() {
		return 0
	}

	return h.layer
}

// TakeHit forwards to the owning entity, making a Hurtbox a transparent proxy.
func (h *Hurtbox) TakeHit(hit Hit) bool { return h.target.TakeHit(hit) }
