package main

import (
	"fmt"
	"image"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// --- Timer demo: Spawner + Spark -------------------------------------------

// Spawner drops a short-lived Spark on a repeating cadence. It shows the Timer
// node: a repeating Timer child ticks with the tree, and Spawner just polls
// IsFinished() each frame (and TimeLeft() for the readout) -- no hand-rolled
// elapsed counter anywhere.
type Spawner struct {
	engine.BaseNode
	timer    *engine.Timer
	sparkImg *ebiten.Image
	spawnSnd *engine.Sound
	n        int
}

func NewSpawner(spawnSnd *engine.Sound) *Spawner {
	s := engine.InitNode(&Spawner{spawnSnd: spawnSnd})
	s.SetName("Spawner")

	s.timer = engine.NewTimer(0.8, false) // repeating
	s.timer.SetName("SpawnTimer")
	s.AddChild(s.timer)

	s.sparkImg = ebiten.NewImage(10, 10) // one shared image for every spark
	s.sparkImg.Fill(color.RGBA{R: 255, G: 230, B: 120, A: 255})

	return s
}

func (s *Spawner) Update(_ float64) {
	if !s.timer.IsFinished() {
		return
	}

	spark := NewSpark(s.sparkImg)
	// Deterministic spread, so the demo needs no rng import.
	spark.Transform().Position = engine.Vector2{X: float64((s.n*53)%200 - 100)}
	s.n++

	s.spawnSnd.PlayVolume(0.4) // softer than the click
	s.AddChild(spark)          // safe: adding to our own children from our own Update
}

func (s *Spawner) Draw(screen *ebiten.Image) {
	engine.DrawText(screen, fmt.Sprintf("next spark: %.1fs", s.timer.TimeLeft()),
		engine.TextOptions{X: 8, Y: 68})
}

// Spark drifts down while a Tween fades and grows it, then removes itself when
// the tween finishes. It owns no draw code -- a Sprite child handles visuals --
// so all it does is move and poll death.IsFinished().
type Spark struct {
	engine.BaseNode
	death *engine.Tween
}

func NewSpark(img *ebiten.Image) *Spark {
	s := engine.InitNode(&Spark{})
	s.SetName("Spark")

	sprite := engine.NewSprite(img)
	sprite.SetName("SparkSprite")
	s.AddChild(sprite)

	// Death animation: fade the sprite out while growing the spark, both over
	// the same 1.5s. Added back-to-back with no Then(), so they run in parallel.
	// When the tween finishes the spark removes itself (poll, like the old Timer).
	s.death = engine.NewTween()
	s.death.SetName("SparkDeath")
	s.death.FadeTo(sprite, 0, 1.5).Ease(engine.EaseInQuad)
	s.death.ScaleTo(s, engine.Vector2{X: 2.5, Y: 2.5}, 1.5).Ease(engine.EaseOutQuad)
	s.AddChild(s.death)

	return s
}

func (s *Spark) Update(dt float64) {
	s.Transform().Position.Y += 80 * dt // drift down

	if s.death.IsFinished() {
		s.QueueFree()
	}
}

// --- Animated beacon --------------------------------------------------------

// newBeacon is a frame-by-frame AnimatedSprite demo: a 6-frame sheet built
// procedurally (color cycling through the spectrum), sliced by TileSet and fed
// to AnimatedSprite at 8 fps. Same fill-an-image trick as the rest of the demo.
func newBeacon() *engine.AnimatedSprite {
	const (
		size   = 24
		frames = 6
	)

	sheet := ebiten.NewImage(size*frames, size)
	for i := range frames {
		hue := float64(i) / frames
		r, g, b := hsv(hue)
		sheet.SubImage(image.Rect(i*size, 0, (i+1)*size, size)).(*ebiten.Image).
			Fill(color.RGBA{R: r, G: g, B: b, A: 255})
	}

	ts := engine.NewTileSet(sheet, size, size)

	imgs := make([]*ebiten.Image, frames)
	for i := range imgs {
		imgs[i] = ts.Frame(i)
	}

	beacon := engine.NewAnimatedSprite(imgs, 8)
	beacon.SetName("Beacon")

	return beacon
}

// hsv maps hue in [0,1) (full sat/value) to RGB -- just enough to make the
// beacon cycle visibly, not a general color library.
func hsv(h float64) (r, g, b uint8) {
	i := int(h * 6)
	f := h*6 - float64(i)
	v, q := 255.0, 255.0*(1-f)
	t := 255.0 * f

	switch i % 6 {
	case 0:
		return uint8(v), uint8(t), 0
	case 1:
		return uint8(q), uint8(v), 0
	case 2:
		return 0, uint8(v), uint8(t)
	case 3:
		return 0, uint8(q), uint8(v)
	case 4:
		return uint8(t), 0, uint8(v)
	default:
		return uint8(v), 0, uint8(q)
	}
}
