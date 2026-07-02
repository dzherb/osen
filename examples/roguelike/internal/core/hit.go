package core

import "osen/engine"

// Hit is one instance of damage dealt by contact: a Hitbox (or a bespoke damage
// dealer like a projectile) hands it to a Hittable. It is the single vocabulary
// for "something hurt something" -- damage, a knockback impulse, and who dealt
// it. Future status effects (buffs, DoT) hang off this struct; nothing applies
// them yet.
type Hit struct {
	Damage    int
	Knockback engine.Vector2 // impulse; on a radial Hitbox only its length (magnitude) is used
	Source    engine.Node    // the dealer: self-exclusion + friendly-fire rules + attribution

	// ponytail: effects deferred. Add `Effects []Effect` here when the first buff
	// or damage-over-time lands; the Hitbox copies the Hit to each target and
	// TakeHit applies them. No effect system exists yet -- don't build one early.
}

// Hittable is anything a Hit can land on: an entity's own body (an Enemy) or a
// detached Hurtbox that routes to one. TakeHit reports whether the hit actually
// landed (i.e. was not swallowed by i-frames), so a caller can free a projectile
// or spawn a spark only on a real hit.
type Hittable interface {
	engine.Node
	TakeHit(Hit) bool
}
