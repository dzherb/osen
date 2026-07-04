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
	shotLift      = 26 * core.Scale // world units the shot "floats" above the floor, for reflections
)

var shotColor = color.RGBA{R: 205, G: 120, B: 235, A: 255} //nolint:gochecknoglobals

// Projectile is an enemy bullet: a Collidable (not a RigidBody, so it never
// pushes) that flies straight, damages the first player it touches, and dies on
// a wall or after shotLife.
type Projectile struct {
	engine.BaseNode
	engine.CollisionState
	core.NetRole

	vel    engine.Vector2
	life   float64
	sprite *engine.Sprite // nil on a headless server; kept for puddle reflection
}

func newProjectile(pos, vel engine.Vector2) *Projectile {
	p := engine.InitNode(&Projectile{vel: vel, life: shotLife})
	p.SetServer()
	p.Transform().Position = pos
	p.SetZIndex(core.DepthZ(pos.Y))
	p.SetName("Projectile")

	p.sprite = core.AttachSprite(p, projectileImage)

	return p
}

// NewNetProjectile builds the client-side copy of an enemy shot (registry
// constructor): the same node with zero flight params -- the spawn snapshot
// seeds position and the client spawn path flips it remote, so it's drawn at its
// interpolated position with no flight or collision logic.
func NewNetProjectile() *Projectile {
	return newProjectile(engine.Vector2{}, engine.Vector2{})
}

// EachReflection implements core.Reflective. Lift mirrors the shot about a
// ground line below it (shotLift), so its puddle reflection floats apart from
// the bullet instead of sitting under it. No-op on a headless server.
func (p *Projectile) EachReflection(emit func(core.Reflection)) {
	if p.sprite == nil {
		return
	}

	emit(core.Reflection{
		Image:     p.sprite.Image,
		Transform: p.sprite.GlobalTransform(),
		Alpha:     p.sprite.Alpha,
		Lift:      shotLift,
	})
}

func (p *Projectile) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: shotSize / 2, HalfHeight: shotSize / 2}
}

func (p *Projectile) Shadow() (width, footOffset float64) {
	return shotSize, shotSize/2 + shotLift
}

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
		// A player's torso hurtbox (the only LayerPlayerHurt collidable) is a
		// core.Hittable that routes the hit to its player; walls just stop the shot.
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
