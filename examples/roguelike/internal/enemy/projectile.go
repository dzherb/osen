package enemy

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

const (
	shotSpeed     = 260
	shotDamage    = 1
	shotKnockback = 160
	shotLife      = 3.0 // seconds before it expires
	shotSize      = 10
)

var shotColor = color.RGBA{R: 205, G: 120, B: 235, A: 255} //nolint:gochecknoglobals

// Projectile is an enemy bullet: a Collidable (not a RigidBody, so it never
// pushes) that flies straight, damages the first player it touches, and dies on
// a wall or after shotLife.
type Projectile struct {
	engine.BaseNode
	engine.CollisionState
	core.NetRole

	vel  engine.Vector2
	life float64
}

func newProjectile(pos, vel engine.Vector2) *Projectile {
	p := engine.InitNode(&Projectile{vel: vel, life: shotLife})
	p.SetServer()
	p.Transform().Position = pos
	p.SetZIndex(core.ZShot)
	p.SetName("Projectile")

	if !core.Headless {
		p.AddChild(engine.NewSprite(projectileImage()))
	}

	return p
}

// NewNetProjectile builds the client-side copy of an enemy shot: drawn at its
// interpolated position, no flight or collision logic (the server owns those).
func NewNetProjectile() *Projectile {
	p := engine.InitNode(&Projectile{}) // remote: zero-value NetRole
	p.SetZIndex(core.ZShot)
	p.SetName("Projectile")
	p.AddChild(engine.NewSprite(projectileImage()))

	return p
}

func (p *Projectile) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: shotSize / 2, HalfHeight: shotSize / 2}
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

	return core.LayerPlayer | core.LayerWall
}

// --- Synchronizable ---------------------------------------------------------

func (p *Projectile) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: core.KindShot, Pos: p.Transform().Position}
}
func (p *Projectile) ApplyNetworkSnapshot(s engine.Snapshot) { p.Transform().Position = s.Pos }

func (p *Projectile) Update(dt float64) {
	if p.IsRemote() {
		return // client copy: position from interpolation only
	}

	for _, c := range p.JustEntered() {
		if target, ok := c.(*player.Player); ok {
			target.TakeHit(shotDamage, core.Normalize(p.vel).Scale(shotKnockback))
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
