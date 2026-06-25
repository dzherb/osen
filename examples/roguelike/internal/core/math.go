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
