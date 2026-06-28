package core

import (
	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Reflective is implemented by entities that should appear in puddle
// reflections (players, enemies, later props). It returns the visual to mirror:
// the current sprite image, that sprite's world (global) transform, and its
// opacity. A nil image means "nothing to reflect this frame" (e.g. headless).
//
// Opt-in by design: floor and walls are sprites too, so the puddle reflects
// only nodes that declare themselves Reflective rather than every sprite it
// finds in the tree.
type Reflective interface {
	ReflectImage() (*ebiten.Image, engine.Transform, float64)
}

// ReflectLifter is an optional add-on to Reflective: a flying entity (e.g. a
// projectile) returns how far above the floor it sits, in world units, so the
// puddle mirrors it about a ground line below the sprite and the reflection
// reads as detached. Reflectives that don't implement it mirror about their
// sprite's bottom edge (lift 0).
type ReflectLifter interface {
	ReflectLift() float64
}
