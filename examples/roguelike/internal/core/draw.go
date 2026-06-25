package core

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
)

// SolidImage is a size x size square filled with c -- the workhorse for the
// demo's flat-color sprites (players, enemies, projectiles, particles).
func SolidImage(size int, c color.Color) *ebiten.Image {
	img := ebiten.NewImage(size, size)
	img.Fill(c)

	return img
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
