package game

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

const (
	shotSpeed     = 260
	shotDamage    = 1
	shotKnockback = 160
	shotLife      = 3.0 // seconds before it expires
	shotSize      = 10
	zShot         = 1 // above living entities, like blood
)

var shotColor = color.RGBA{R: 205, G: 120, B: 235, A: 255}

// Projectile is an enemy bullet: a Collidable (not a RigidBody, so it never
// pushes) that flies straight, damages the first player it touches, and dies on
// a wall or after shotLife. Client+server gameplay, but not Synchronizable yet
// -- phase 4 can add snapshots if bullets need to be authoritative.
type Projectile struct {
	engine.BaseNode
	engine.CollisionState

	vel  engine.Vector2
	life float64
}

func newProjectile(pos, vel engine.Vector2) *Projectile {
	p := engine.InitNode(&Projectile{vel: vel, life: shotLife})
	p.Transform().Position = pos
	p.SetZIndex(zShot)
	p.SetName("Projectile")
	p.AddChild(engine.NewSprite(projectileImage()))

	return p
}

func (p *Projectile) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: shotSize / 2, HalfHeight: shotSize / 2}
}
func (p *Projectile) Layer() uint32 { return layerEnemyShot }
func (p *Projectile) Mask() uint32  { return layerPlayer | layerWall }

func (p *Projectile) Update(dt float64) {
	for _, c := range p.JustEntered() {
		if target, ok := c.(*Player); ok {
			target.TakeHit(shotDamage, normalize(p.vel).Scale(shotKnockback))
			p.QueueFree()

			return
		}

		if c.Layer()&layerWall != 0 { // hit a wall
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

var shotImg *ebiten.Image

func projectileImage() *ebiten.Image {
	if shotImg == nil {
		shotImg = solidImage(shotSize, shotColor)
	}

	return shotImg
}
