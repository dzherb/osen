package core

import (
	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Reflection is one mirrorable visual piece: an image, its world (global)
// transform, opacity, and how far it floats above the floor. Lift > 0 mirrors
// the piece about a ground line below the sprite (for flying things like a
// projectile); 0 mirrors about the sprite's bottom edge (a grounded body).
type Reflection struct {
	Image     *ebiten.Image
	Transform engine.Transform
	Alpha     float64
	Lift      float64
}

// Reflective is implemented by entities that should appear in puddle
// reflections (players, enemies, projectiles, blood). EachReflection calls emit
// for every visual piece to mirror: once for a single-sprite entity, many times
// for a particle burst.
//
// Opt-in by design: floor and walls are sprites too, so the puddle reflects
// only nodes that declare themselves Reflective rather than every sprite it
// finds in the tree.
type Reflective interface {
	EachReflection(emit func(Reflection))
}
