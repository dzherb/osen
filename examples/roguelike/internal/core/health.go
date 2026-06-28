package core

import "osen/engine"

// Damageable is anything a hit can land on. Entities talk through this
// interface, never through concrete *Player/*Enemy types -- that is what keeps
// the package split (enemy, player) free of import cycles. It is the union of
// the two narrower contracts a Hitbox cares about.
type Damageable interface {
	engine.Node
	Hittable
}

// Hittable takes a damaging hit (enemies, players hurt by enemies).
type Hittable interface {
	TakeHit(dmg int, knockback engine.Vector2)
}

// Shovable takes a knockback impulse with no damage -- the co-op PvP rule. A
// Hitbox shoves a target that implements this instead of damaging it, so a
// player's swing knocks a teammate around but can't hurt them. Only Player
// implements it, so the Hitbox needs no concrete-type knowledge.
type Shovable interface {
	Shove(impulse engine.Vector2)
}

// Resist scales an incoming knockback impulse by 1/mass, so a heavier body
// (higher mass) is shoved less while the hit direction is unchanged. mass <= 0
// is treated as 1 (no resistance) -- a guard against a zero default sending a
// body to infinity.
func Resist(impulse engine.Vector2, mass float64) engine.Vector2 {
	if mass <= 0 {
		return impulse
	}

	return impulse.Scale(1 / mass)
}

// Health is an embeddable mixin (like engine.CollisionState): HP plus an
// i-frame timer so repeated contact can't drain a target every frame. The
// entity owning it decides what a hit does (knockback, death) in its TakeHit.
type Health struct {
	HP, Max int

	invuln float64 // seconds of invulnerability remaining
}

func NewHealth(maxHP int) Health { return Health{HP: maxHP, Max: maxHP} }

func (h *Health) IsDead() bool { return h.HP <= 0 }

// Invulnerable reports whether i-frames are currently active (a recent hit).
func (h *Health) Invulnerable() bool { return h.invuln > 0 }

// Hurt applies dmg unless still in i-frames (or already dead) and opens a fresh
// invulnerability window. Returns whether the hit actually landed, so callers
// only apply knockback/effects on a real hit.
func (h *Health) Hurt(dmg int, iframes float64) bool {
	if h.invuln > 0 || h.IsDead() {
		return false
	}

	h.HP -= dmg
	h.invuln = iframes

	return true
}

// TickInvuln counts down the i-frame window; call it from the owner's Update.
func (h *Health) TickInvuln(dt float64) {
	if h.invuln > 0 {
		h.invuln -= dt
	}
}

// InvulnLeft is the seconds of i-frames remaining, exposed so the owner can
// drive a blink phase from how far into the window it is.
func (h *Health) InvulnLeft() float64 { return h.invuln }

// ArmInvuln (re)opens an i-frame window of the given length unless one is
// already counting, so a client can reflect the server's on/off i-frame state
// while letting its own Update tick the phase down locally.
func (h *Health) ArmInvuln(iframes float64) {
	if h.invuln <= 0 {
		h.invuln = iframes
	}
}

// ClearInvuln ends the i-frame window immediately.
func (h *Health) ClearInvuln() { h.invuln = 0 }
