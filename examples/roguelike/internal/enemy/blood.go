package enemy

import (
	"image/color"
	"math"
	"math/rand"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

const (
	bloodCount    = 9
	bloodLife     = 0.45 // seconds
	bloodSize     = 4
	bloodSpeedMin = 120
	bloodSpeedMax = 320
	bloodSpread   = 1.4  // total cone (radians) around the hit direction
	bloodDamp     = 0.88 // per-frame velocity decay
)

var bloodColor = color.RGBA{R: 200, G: 25, B: 25, A: 255} //nolint:gochecknoglobals

// spawnBlood scatters a burst of particles from `at`, flung in a cone around
// `dir` (the swing direction). Added to parent (the scene) in world space.
// ponytail: hand-rolled rather than engine Tween -- particles need velocity
// damping, which Tween's linear interpolation doesn't model.
func spawnBlood(parent engine.Node, at, dir engine.Vector2) {
	base := math.Atan2(dir.Y, dir.X)

	for range bloodCount {
		angle := base + (rand.Float64()-0.5)*bloodSpread
		speed := bloodSpeedMin + rand.Float64()*(bloodSpeedMax-bloodSpeedMin)
		vel := engine.Vector2{X: math.Cos(angle) * speed, Y: math.Sin(angle) * speed}

		parent.QueueAddChild(newBloodParticle(at, vel))
	}
}

// BloodParticle is a tiny sprite that flies out, decelerates, fades, and frees
// itself -- a fire-and-forget cosmetic. Not a Synchronizable: purely client
// decoration, so it never touches the network layer.
type BloodParticle struct {
	engine.BaseNode

	sprite  *engine.Sprite
	vel     engine.Vector2
	life    float64
	maxLife float64
}

func newBloodParticle(pos, vel engine.Vector2) *BloodParticle {
	p := engine.InitNode(&BloodParticle{vel: vel, life: bloodLife, maxLife: bloodLife})
	p.Transform().Position = pos
	p.SetZIndex(core.ZBlood)
	p.SetName("Blood")

	p.sprite = engine.NewSprite(bloodImage())
	p.AddChild(p.sprite)

	return p
}

func (p *BloodParticle) Update(dt float64) {
	p.life -= dt
	if p.life <= 0 {
		p.QueueFree()

		return
	}

	p.Transform().Position = p.Transform().Position.Add(p.vel.Scale(dt))
	p.vel = p.vel.Scale(bloodDamp)
	p.sprite.Alpha = p.life / p.maxLife // fade out over its life
}

var bloodImg *ebiten.Image //nolint:gochecknoglobals

func bloodImage() *ebiten.Image {
	if bloodImg == nil {
		bloodImg = core.SolidImage(bloodSize, bloodColor)
	}

	return bloodImg
}
