package core

import "osen/engine"

// Normalize returns v scaled to unit length, or zero for the zero vector.
func Normalize(v engine.Vector2) engine.Vector2 {
	l := v.Length()
	if l == 0 {
		return engine.Vector2{}
	}

	return v.Scale(1 / l)
}

// Clamp01 clamps v to [0, 1].
func Clamp01(v float64) float64 {
	return ClampF(v, 0, 1)
}

// ClampF clamps v to [lo, hi]; if lo > hi (e.g. a room smaller than the view) it
// returns the midpoint instead of jumping to a corner.
func ClampF(v, lo, hi float64) float64 {
	if lo > hi {
		return (lo + hi) / 2
	}

	if v < lo {
		return lo
	}

	if v > hi {
		return hi
	}

	return v
}

// HashFrac01 scrambles n (Knuth's multiplicative hash) into a deterministic
// fraction in [0, 1). Meant for spreading entities that share a sequential id
// source -- a spawn batch, a room's walkers -- across a cycle (a phase, a
// delay) so they don't move in lockstep just because they were created back
// to back; a plain mod of consecutive ids only alternates a couple of
// remainders instead of covering the range.
func HashFrac01(n uint64) float64 {
	const knuth = 2654435761

	return float64(n*knuth%1_000_000) / 1_000_000
}
