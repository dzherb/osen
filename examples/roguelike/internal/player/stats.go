package player

import "osen/examples/roguelike/internal/core"

// Stats is the player's tunable combat/movement profile. It lives on the Player
// as a value field (not consts), so a future upgrade is just a mutation of this
// struct -- no modifier framework needed yet. New stats (e.g. crit, lifesteal)
// are added here and read where they apply.
type Stats struct {
	MaxHP        int
	Speed        float64 // pixels/second
	IFrames      float64 // seconds of invulnerability after a hit
	AttackDamage int
	AttackReach  float64 // how far ahead of the player the swing spawns
	AttackCD     float64 // seconds between swings
	HitKnockback float64 // impulse magnitude applied to whatever a swing hits
	// Mass is knockback resistance: incoming impulse is divided by it (a
	// prokachable stat). 1 = baseline, higher = sturdier.
	Mass float64
}

// DefaultStats is the baseline a fresh Player starts from.
var DefaultStats = Stats{ //nolint:gochecknoglobals
	MaxHP:        15,
	Speed:        170 * core.Scale,
	IFrames:      1,
	AttackDamage: 3,
	AttackReach:  26 * core.Scale,
	AttackCD:     0.3,
	HitKnockback: 620 * core.Scale,
	Mass:         1,
}
