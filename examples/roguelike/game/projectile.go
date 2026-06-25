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
	auth engine.Authority // server flies+resolves it; the client copy is drawn-only
}

func newProjectile(pos, vel engine.Vector2) *Projectile {
	p := engine.InitNode(&Projectile{vel: vel, life: shotLife, auth: engine.AuthorityServer})
	p.Transform().Position = pos
	p.SetZIndex(zShot)
	p.SetName("Projectile")

	if !Headless {
		p.AddChild(engine.NewSprite(projectileImage()))
	}

	return p
}

// NewNetProjectile builds the client-side copy of an enemy shot: drawn at its
// interpolated position, no flight or collision logic (the server owns those).
func NewNetProjectile() *Projectile {
	p := engine.InitNode(&Projectile{auth: engine.AuthorityRemote})
	p.SetZIndex(zShot)
	p.SetName("Projectile")
	p.AddChild(engine.NewSprite(projectileImage()))

	return p
}

func (p *Projectile) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: shotSize / 2, HalfHeight: shotSize / 2}
}

func (p *Projectile) Layer() uint32 {
	if p.auth == engine.AuthorityRemote {
		return 0
	}

	return layerEnemyShot
}

func (p *Projectile) Mask() uint32 {
	if p.auth == engine.AuthorityRemote {
		return 0
	}

	return layerPlayer | layerWall
}

// --- Synchronizable ---------------------------------------------------------

func (p *Projectile) Authority() engine.Authority { return p.auth }
func (p *Projectile) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: KindShot, Pos: p.Transform().Position}
}
func (p *Projectile) ApplyNetworkSnapshot(s engine.Snapshot) { p.Transform().Position = s.Pos }

func (p *Projectile) Update(dt float64) {
	if p.auth == engine.AuthorityRemote {
		return // client copy: position from interpolation only
	}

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
