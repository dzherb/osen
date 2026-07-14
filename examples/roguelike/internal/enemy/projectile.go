package enemy

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

const (
	shotSpeed     = 260 * core.Scale
	shotDamage    = 1
	shotKnockback = 160 * core.Scale
	shotLife      = 3.0 // seconds before it expires
	shotSize      = 10 * core.Scale

	// shotLift is the altitude the shot flies at (core.Elevation.Z): its node
	// still tracks the FLOOR beneath it -- that's where collision happens, like
	// everything else in this top-down world -- and this is purely how far above
	// that floor the bullet is drawn. It lifts the sprite and leaves the shadow on
	// the ground; the growing gap between them is what reads as flight.
	shotLift = 26 * core.Scale
)

var shotColor = color.RGBA{R: 205, G: 120, B: 235, A: 255} //nolint:gochecknoglobals

// Projectile is an enemy bullet: a Collidable (not a RigidBody, so it never
// pushes) that flies straight, damages the first player it touches, and dies on
// a wall or after shotLife.
//
// Its position is the point on the FLOOR the shot is passing over, not where the
// bullet is drawn -- the ground-origin rule (core/elevation.go) applies to a
// thing in mid-air too. That's what keeps a shot's collision honest: the old
// version put the node up where the sprite was, so the bullet collided with the
// player's footprint as if it were standing that far north, and every contact
// landed off by shotLift.
type Projectile struct {
	engine.BaseNode
	engine.CollisionState
	core.NetRole
	core.Elevation // flies at shotLift; see the const

	vel    engine.Vector2
	life   float64
	sprite *engine.Sprite // nil on a headless server; kept for puddle reflection
}

func newProjectile(pos, vel engine.Vector2) *Projectile {
	p := engine.InitNode(&Projectile{
		Elevation: core.Elevation{Z: shotLift},
		vel:       vel,
		life:      shotLife,
	})
	p.SetServer()
	p.Transform().Position = pos
	p.SetZIndex(core.DepthZ(pos.Y))
	p.SetName("Projectile")

	p.sprite = core.AttachSprite(p, projectileImage)
	if p.sprite != nil {
		// Up in the air, over its own shadow: the shot's block stands on the middle
		// of its bottom edge, like every placeholder square.
		core.SeatSprite(p.sprite, engine.BottomOrigin(p.sprite.Image), p.Z)
	}

	return p
}

// NewNetProjectile builds the client-side copy of an enemy shot (registry
// constructor): the same node with zero flight params -- the spawn snapshot
// seeds position and the client spawn path flips it remote, so it's drawn at its
// interpolated position with no flight or collision logic.
func NewNetProjectile() *Projectile {
	return newProjectile(engine.Vector2{}, engine.Vector2{})
}

// EachReflection implements core.Reflective. Lift is the ground clearance, so
// the puddle mirrors the shot about the floor it's flying over -- the reflection
// floats apart from the bullet instead of sitting under it. No-op on a headless
// server.
func (p *Projectile) EachReflection(emit func(core.Reflection)) {
	if p.sprite == nil {
		return
	}

	emit(core.Reflection{
		Image:     p.sprite.Image,
		Transform: p.sprite.GlobalTransform(),
		Origin:    p.sprite.Origin,
		Alpha:     p.sprite.Alpha,
		Lift:      p.Z,
	})
}

// Shape is the shot's footprint on the floor -- what it collides with. Flat
// top-down; p.Z says where it's drawn, not where it hits.
func (p *Projectile) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: shotSize / 2, HalfHeight: shotSize / 2}
}

// Shadow is the shot's shadow, cast on the floor directly under it -- the visual
// tell that it's airborne, since the sprite is drawn p.Z above this point.
func (p *Projectile) Shadow() float64 { return shotSize }

func (p *Projectile) Layer() uint32 {
	if p.IsRemote() {
		return 0
	}

	return core.LayerEnemyShot
}

func (p *Projectile) Mask() uint32 {
	if p.IsRemote() {
		return 0
	}

	return core.LayerPlayerHurt | core.LayerWall // hit the torso hurtbox, not the feet
}

// --- Synchronizable ---------------------------------------------------------

func (p *Projectile) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: core.KindShot, Pos: p.Transform().Position}
}
func (p *Projectile) ApplyNetworkSnapshot(s engine.Snapshot) { p.Transform().Position = s.Pos }

func (p *Projectile) Update(dt float64) {
	p.SetZIndex(core.DepthZ(p.Transform().Position.Y)) // top-down depth (server + client)

	if p.IsRemote() {
		return // client copy: position from interpolation only
	}

	for _, c := range p.JustEntered() {
		// A player's hurtbox (the only LayerPlayerHurt collidable) is a
		// core.Hittable that routes the hit to its player; walls just stop the shot.
		// Overlap is decided flat on the floor -- shotLift only says where the
		// bullet is DRAWN, and nothing in the sim asks.
		if target, ok := c.(core.Hittable); ok {
			target.TakeHit(core.Hit{
				Damage:    shotDamage,
				Knockback: core.Normalize(p.vel).Scale(shotKnockback),
				Source:    p,
			})
			p.QueueFree()

			return
		}

		if c.Layer()&core.LayerWall != 0 { // hit a wall
			p.QueueFree()

			return
		}
	}

	p.life -= dt
	if p.life <= 0 {
		p.QueueFree()

		return
	}

	p.Transform().Position = p.Transform().Position.Add(p.vel.Scale(dt))
}

var shotImg *ebiten.Image //nolint:gochecknoglobals

func projectileImage() *ebiten.Image {
	if shotImg == nil {
		shotImg = core.SolidImage(shotSize, shotColor)
	}

	return shotImg
}
