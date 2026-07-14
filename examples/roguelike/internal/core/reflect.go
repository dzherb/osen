package core

import (
	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Reflection is one mirrorable visual piece: an image, its world (global)
// transform, the origin it is drawn about, opacity, and how far it floats above
// the floor. The mirror line is the image's bottom edge (found from the origin,
// so art already standing on its own ground point mirrors about it) pushed a
// further Lift down, so a flying thing's reflection detaches from it.
type Reflection struct {
	Image     *ebiten.Image
	Transform engine.Transform
	Origin    engine.Vector2 // as engine.Sprite.Origin, in image px; pass the sprite's own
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
