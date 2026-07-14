package core

import (
	"osen/engine"
)

// The game is DRAWN from the side but SIMULATED from above (Stardew/Isaac). The
// two only stay in sync if one rule holds everywhere:
//
//	a node's origin is its GROUND point -- where the body touches the floor.
//
// Physics, collision, steering and contact are then a flat top-down world with
// no notion of height at all (pacman rules): a shape's Y is "north in the room",
// never "up in the air". That layer must never learn about the sprites.
//
// Elevation is the one thing that DOES know: Z, how far a body floats above the
// floor it is standing on. It is a pure VIEW quantity -- it moves what is drawn
// and nothing else:
//
//   - the sprite (and anything cosmetic hung off it) lifts by -Z on screen,
//   - the SHADOW stays down on the floor at the origin,
//   - a puddle reflection mirrors about a line Z below the sprite.
//
// That separation is the whole illusion: the growing gap between a thing and its
// own shadow is what reads as "airborne". See SeatSprite, Shadower, Reflection.
//
// There is deliberately NO body-height axis, and no "does this attack reach that
// altitude" test. An earlier pass had both; they never rejected a single hit,
// because every body in the game stands on the floor and every attack sweeps up
// from it. Height bands were a guess at a rule for flying enemies that don't
// exist yet -- and when they do, a collision LAYER (a flyer that spikes and pits
// simply don't mask) is the likelier answer than an altitude interval. Z is the
// fact; the rule that reads it can be written when there is something to read it
// for. `Z > 0` is already "this thing is flying".
//
// ponytail: view-only by design. The moment Z gates gameplay -- a flyer clearing
// a pit, a levitation buff dodging a bite -- that gate goes in the entity's
// Layer()/Mask(), which is two lines, not a new abstraction here.
//
// Kept in core, not the engine: reading Y as "north" plus a separate height axis
// is this game's top-down projection, not something every osen game wants (a
// side-scroller's Y already IS height).
// Embed it and set Z directly -- `e.Z = 60` levitates a body, and nothing in the
// simulation changes: the footprint stays exactly where it was. There are no
// accessors, because there is nothing to guard: one public float IS the feature.
type Elevation struct {
	Z float64 // ground clearance of the origin (0 = on the floor)
}

// SeatSprite is the ONE place the ground-origin convention meets the art: origin
// is the PIXEL of the image that stands on the node's ground point (see
// engine.Sprite.Origin -- engine.BottomOrigin for art whose bottom edge is the
// floor, a bit higher for art that should sink its feet into it), and z lifts
// the drawing off that ground point. Call it once at construction for a body of
// fixed elevation, or each frame for one whose Z moves.
//
// The origin does the seating, so the art's height and draw scale don't appear
// here at all: swapping in art of another size, or squashing the sprite, keeps
// it planted for free.
func SeatSprite(s *engine.Sprite, origin engine.Vector2, z float64) {
	if s == nil {
		return // headless server: no sprite, nothing to seat
	}

	s.Origin = origin
	s.Transform().Position.Y = -z
}
