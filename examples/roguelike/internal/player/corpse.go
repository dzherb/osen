package player

import (
	"math"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

const corpseReflectLift = -9

type Corpse struct {
	engine.BaseNode

	sprite *engine.Sprite
}

func newCorpse(pos engine.Vector2) *Corpse {
	c := engine.InitNode(&Corpse{})
	c.Transform().Position = pos
	c.SetZIndex(core.DepthZ(pos.Y))
	c.SetName("Corpse")

	c.sprite = core.AttachSprite(c, corpseImage)
	if c.sprite != nil {
		c.sprite.Transform().Scale = engine.Vector2{X: spriteScale, Y: spriteScale}
	}

	return c
}

// corpse art -----------------------------------------------------------------
//
// The body is the right-facing idle frame turned on its side. It's *pre-rotated*
// into a new image (not rotated via the sprite transform) so the sprite's
// on-screen height equals its image height -- the puddle reflection derives the
// mirror line from Image.Bounds, so a transform-rotated sprite would reflect as
// if still upright and land off the puddle. Baked once, off the headless server.
var (
	corpseOnce sync.Once     //nolint:gochecknoglobals
	corpseImg  *ebiten.Image //nolint:gochecknoglobals
)

func corpseImage() *ebiten.Image {
	corpseOnce.Do(func() {
		corpseImg = rotate90(loadPlayerFrames()[faceRight][0])
	})

	return corpseImg
}

// rotate90 returns img turned a quarter-turn (dimensions swapped), so a tall
// upright frame becomes a body lying on its side.
func rotate90(img *ebiten.Image) *ebiten.Image {
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())

	out := ebiten.NewImage(b.Dy(), b.Dx()) // dims swapped

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(-w/2, -h/2)
	op.GeoM.Rotate(-math.Pi / 2)
	op.GeoM.Translate(h/2, w/2)
	out.DrawImage(img, op)

	return out
}

func (c *Corpse) EachReflection(emit func(core.Reflection)) {
	if c.sprite == nil {
		return
	}

	emit(core.Reflection{
		Image:     c.sprite.Image,
		Transform: c.sprite.GlobalTransform(),
		Origin:    c.sprite.Origin,
		Alpha:     c.sprite.Alpha,
		Lift:      corpseReflectLift,
	})
}
