package core

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// SolidImage is a size x size square filled with c -- the workhorse for the
// demo's flat-color sprites (players, enemies, projectiles, particles). size is
// a world-unit length (often size*core.Scale), rounded to whole pixels here so
// callers pass their native-scale sizes directly.
func SolidImage(size float64, c color.Color) *ebiten.Image {
	img := ebiten.NewImage(int(math.Round(size)), int(math.Round(size)))
	img.Fill(c)

	return img
}

// AttachSprite adds a sprite to n, or does nothing and returns nil on a
// headless server (no graphics context). makeImg is only called off the server,
// so it can touch the GPU freely. This is the one place the Headless check for
// sprite creation lives -- entity constructors call it instead of repeating
// `if !Headless { AddChild(NewSprite(...)) }`.
func AttachSprite(n engine.Node, makeImg func() *ebiten.Image) *engine.Sprite {
	if Headless {
		return nil
	}

	s := engine.NewSprite(makeImg())
	n.AddChild(s)

	return s
}

func AttachAnimatedSprite(
	n engine.Node,
	makeImgs func() []*ebiten.Image,
	fps float64,
) *engine.AnimatedSprite {
	if Headless {
		return nil
	}

	s := engine.NewAnimatedSprite(makeImgs(), fps)
	n.AddChild(s)

	return s
}

// Dim scales an RGBA's brightness by f (alpha unchanged) -- used for enemy
// idle/corpse tints.
func Dim(c color.RGBA, f float64) color.RGBA {
	return color.RGBA{
		R: uint8(float64(c.R) * f),
		G: uint8(float64(c.G) * f),
		B: uint8(float64(c.B) * f),
		A: c.A,
	}
}

// FillRect draws a solid rectangle in screen space (HUD, minimap, menu dimming,
// floor checkerboard). whitePixel is a 1x1 image scaled+tinted into the rect;
// lazy so the ebiten image is built at draw time, after the game loop is up.
func FillRect(screen *ebiten.Image, x, y, w, h float64, c color.Color) {
	if w <= 0 || h <= 0 {
		return
	}

	if whitePixel == nil {
		whitePixel = ebiten.NewImage(1, 1)
		whitePixel.Fill(color.White)
	}

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(w, h)
	op.GeoM.Translate(x, y)
	op.ColorScale.ScaleWithColor(c)
	screen.DrawImage(whitePixel, op)
}

var whitePixel *ebiten.Image //nolint:gochecknoglobals
