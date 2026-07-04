package level

import (
	"image/color"
	"math"
	"math/rand"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// Splash is a one-shot droplet burst kicked up where a foot crosses the water:
// a few specks flung upward that arc back down under gravity and fade. Purely
// local decoration (each client makes its own from observed movement, like the
// reflection), so no network sync -- just a node that frees itself on a timer.
//
// ponytail: hand-rolled like BloodBurst rather than a Tween -- the droplets need
// gravity, which Tween's linear interpolation doesn't model.
type Splash struct {
	engine.BaseNode

	drops []drop
	age   float64
}

type drop struct {
	off engine.Vector2
	vel engine.Vector2
}

const (
	splashCount    = 8
	splashLife     = 0.35           // seconds
	splashSize     = 2 * core.Scale // droplet square, world px
	splashSpeedMin = 24 * core.Scale
	splashSpeedMax = 70 * core.Scale
	splashSpread   = 1.5 // cone (radians) around straight up
	splashGravity  = 230 // world px/s^2 pulling droplets back down
)

var splashColor = color.RGBA{R: 180, G: 210, B: 235, A: 220} //nolint:gochecknoglobals

func NewSplash() *Splash {
	s := engine.InitNode(&Splash{})
	s.SetName("Splash") // z is set per-spawn from world y (DepthZ), so it sorts with entities

	return s
}

func (s *Splash) Ready() {
	s.drops = make([]drop, splashCount)
	for i := range s.drops {
		angle := -math.Pi/2 + (rand.Float64()-0.5)*splashSpread // fan out from straight up
		speed := splashSpeedMin + rand.Float64()*(splashSpeedMax-splashSpeedMin)
		s.drops[i].vel = engine.Vector2{X: math.Cos(angle) * speed, Y: math.Sin(angle) * speed}
	}
}

func (s *Splash) Update(dt float64) {
	s.age += dt
	if s.age >= splashLife {
		s.QueueFree()

		return
	}

	for i := range s.drops {
		d := &s.drops[i]
		d.vel.Y += splashGravity * dt
		d.off = d.off.Add(d.vel.Scale(dt))
	}
}

func (s *Splash) Draw(screen *ebiten.Image) {
	gt := s.GlobalTransform() // screen space during the camera's DrawTree
	img := splashImage()
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	alpha := float32(1 - s.age/splashLife)

	for i := range s.drops {
		d := &s.drops[i]

		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(-float64(w)/2, -float64(h)/2)
		op.GeoM.Scale(gt.Scale.X, gt.Scale.Y)
		op.GeoM.Translate(gt.Position.X+d.off.X*gt.Scale.X, gt.Position.Y+d.off.Y*gt.Scale.Y)
		op.ColorScale.ScaleAlpha(alpha)
		screen.DrawImage(img, op)
	}
}

var splashImg *ebiten.Image //nolint:gochecknoglobals

func splashImage() *ebiten.Image {
	if splashImg == nil {
		splashImg = core.SolidImage(splashSize, splashColor)
	}

	return splashImg
}
