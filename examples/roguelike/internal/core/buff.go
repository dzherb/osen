package core

// BuffKind identifies a buff's type for stacking purposes: applying two buffs of
// the same Kind never runs both at once -- a torch ember and standing in lava
// are different Buff values sharing Kind=BuffBurning, so the second application
// merges into the first instead of doubling up.
type BuffKind int

const (
	BuffBurning BuffKind = iota
	BuffRegen
	BuffFrozen
	BuffLevitate
	BuffSpeed
)

// String names a BuffKind for display (the /buff command, a future HUD tooltip).
func (k BuffKind) String() string {
	switch k {
	case BuffBurning:
		return "burning"
	case BuffRegen:
		return "regen"
	case BuffFrozen:
		return "frozen"
	case BuffLevitate:
		return "levitate"
	case BuffSpeed:
		return "speed"
	default:
		return "buff"
	}
}

// Buff is one timed effect. It carries no game rules itself -- Tick/OnApply/
// OnExpire are closures the caller supplies, so the same three hooks drive
// damage-over-time (health), a temporary stat multiplier (stats), a movement
// gate (frozen, checked via Has), a visual (attach/detach a child in OnApply/
// OnExpire), or a state flag (levitate) -- one mechanism, not one per category.
type Buff struct {
	Kind      BuffKind
	Magnitude float64 // meaning depends on Kind (e.g. damage/sec for BuffBurning); read by Merge
	Duration  float64 // remaining seconds; ignored if Permanent
	Permanent bool    // lasts until Remove is called (e.g. "until you leave the forest")

	Tick func(dt float64) // called every frame the buff is active
	// OnApply runs once, when the buff actually starts (fresh, or after a
	// Merge-less refresh expires the old instance).
	OnApply func()
	// OnExpire runs once, when the buff ends: timeout, Remove, or a Merge-less
	// refresh replacing it.
	OnExpire func()

	// Merge decides how a second application of the same Kind combines with the
	// one already active, returning the buff that survives. Only set this for
	// buffs with no OnApply/OnExpire side effects to re-run (DoT/HoT magnitude
	// comparisons like KeepStrongest) -- anything relying on OnApply setup
	// (e.g. a stat multiplier) should leave Merge nil so a re-application cleanly
	// expires the old instance and applies the new one.
	Merge func(existing, incoming Buff) Buff
}

// KeepStrongest is a Merge policy: keep whichever buff has the higher Magnitude,
// stretched to the longer of the two remaining Durations -- so a weak burn
// topped up by a strong one keeps the stronger tick without losing the longer
// clock. Fits DoT/HoT buffs (no OnApply/OnExpire side effects).
func KeepStrongest(existing, incoming Buff) Buff {
	winner := incoming
	if existing.Magnitude > incoming.Magnitude {
		winner = existing
	}

	if existing.Duration > winner.Duration {
		winner.Duration = existing.Duration
	}

	if incoming.Duration > winner.Duration {
		winner.Duration = incoming.Duration
	}

	return winner
}

// Buffs is an embeddable mixin (like Health): the list of buffs currently active
// on a node. Embed it, call Tick every Update, and Apply/Has/Remove from
// wherever a hit or pickup grants an effect.
type Buffs struct {
	active []Buff

	// ticking is set for the duration of Tick's own loop. A Tick/OnExpire
	// callback is free to call Apply/Remove/Clear on this same Buffs (e.g. "every
	// N seconds, grant a random buff from a pool", or "on expire, chain into a
	// follow-up debuff") -- ticking routes that reentrant call into pending
	// instead of letting it touch active mid-loop, which would otherwise get
	// silently clobbered by Tick's own filter-in-place pass.
	ticking bool
	pending []func()
}

// Apply adds b. A buff of the same Kind already active merges via b.Merge (or
// cur.Merge if b has none); with no Merge rule at all, the old instance is
// cleanly expired (OnExpire) and the new one applied fresh (OnApply) -- one
// instance per Kind, always.
func (bs *Buffs) Apply(b Buff) {
	if bs.ticking {
		bs.pending = append(bs.pending, func() { bs.Apply(b) })

		return
	}

	for i, cur := range bs.active {
		if cur.Kind != b.Kind {
			continue
		}

		merge := b.Merge
		if merge == nil {
			merge = cur.Merge
		}

		if merge != nil {
			bs.active[i] = merge(cur, b)

			return
		}

		if cur.OnExpire != nil {
			cur.OnExpire()
		}

		bs.active[i] = b

		if b.OnApply != nil {
			b.OnApply()
		}

		return
	}

	bs.active = append(bs.active, b)

	if b.OnApply != nil {
		b.OnApply()
	}
}

// Tick advances every active buff by dt, running its Tick hook and expiring
// (running OnExpire and dropping) any whose Duration has run out. Call once per
// Update.
func (bs *Buffs) Tick(dt float64) {
	bs.ticking = true

	alive := bs.active[:0]

	for _, b := range bs.active {
		if b.Tick != nil {
			b.Tick(dt)
		}

		if !b.Permanent {
			b.Duration -= dt
			if b.Duration <= 0 {
				if b.OnExpire != nil {
					b.OnExpire()
				}

				continue
			}
		}

		alive = append(alive, b)
	}

	bs.active = alive
	bs.ticking = false

	pending := bs.pending
	bs.pending = nil

	for _, fn := range pending {
		fn()
	}
}

// Has reports whether a buff of the given Kind is currently active -- e.g. a
// Frozen check gating movement/attacks.
func (bs *Buffs) Has(kind BuffKind) bool {
	for _, b := range bs.active {
		if b.Kind == kind {
			return true
		}
	}

	return false
}

// Active returns a snapshot of every buff currently active, for read-only
// introspection (a HUD, the /buff show command) -- mutating the result has no
// effect on bs.
func (bs *Buffs) Active() []Buff {
	return append([]Buff(nil), bs.active...)
}

// Remove ends a buff early (e.g. death clearing all buffs, or a cleanse
// pickup), running OnExpire the same as a natural timeout. No-op if kind isn't
// active.
func (bs *Buffs) Remove(kind BuffKind) {
	if bs.ticking {
		bs.pending = append(bs.pending, func() { bs.Remove(kind) })

		return
	}

	for i, b := range bs.active {
		if b.Kind != kind {
			continue
		}

		if b.OnExpire != nil {
			b.OnExpire()
		}

		bs.active = append(bs.active[:i], bs.active[i+1:]...)

		return
	}
}

// Clear ends every active buff immediately, running each OnExpire -- used on
// death/respawn so nothing a buff set up (a stat mod, an attached visual)
// outlives it.
func (bs *Buffs) Clear() {
	if bs.ticking {
		bs.pending = append(bs.pending, bs.Clear)

		return
	}

	for _, b := range bs.active {
		if b.OnExpire != nil {
			b.OnExpire()
		}
	}

	bs.active = nil
}

// NewBurning is a damage-over-time buff: Hurt(hp, ..., 0) for dps*dt every tick
// (0 i-frames, so a burn can't gate itself out -- it only stops landing while a
// real hit's invuln window is open, same as any other damage). Two burns of
// different strength (a torch ember vs standing in lava) merge via KeepStrongest
// instead of stacking.
func NewBurning(hp *Health, dps, duration float64) Buff {
	carry := 0.0 // fractional HP carried between ticks (Hurt takes an int)

	return Buff{
		Kind:      BuffBurning,
		Magnitude: dps,
		Duration:  duration,
		Tick: func(dt float64) {
			carry += dps * dt
			if whole := int(carry); whole > 0 {
				carry -= float64(whole)
				hp.Hurt(whole, 0)
			}
		},
		Merge: KeepStrongest,
	}
}

// NewRegen heals hp for hps*dt every tick, for duration seconds (permanent if
// permanent is true, e.g. a passive regen upgrade that lasts the whole run).
func NewRegen(hp *Health, hps, duration float64, permanent bool) Buff {
	carry := 0.0

	return Buff{
		Kind:      BuffRegen,
		Magnitude: hps,
		Duration:  duration,
		Permanent: permanent,
		Tick: func(dt float64) {
			carry += hps * dt
			if whole := int(carry); whole > 0 {
				carry -= float64(whole)
				hp.Heal(whole)
			}
		},
		Merge: KeepStrongest,
	}
}

// NewStatMod is a temporary multiplier on any float64 stat field (Speed,
// AttackDamage as a float, ...): OnApply saves the current value and scales it,
// OnExpire restores it. Works for both Player.Stats and Enemy.Stats (or any
// other float64 field) since it only needs a pointer to it. Leave Merge nil (the
// default): a re-application cleanly restores then re-scales rather than
// stacking multipliers.
func NewStatMod(kind BuffKind, stat *float64, mult, duration float64) Buff {
	var base float64

	return Buff{
		Kind:     kind,
		Duration: duration,
		OnApply:  func() { base = *stat; *stat = base * mult },
		OnExpire: func() { *stat = base },
	}
}
