package engine

import (
	"github.com/hajimehoshi/ebiten/v2"
)

// Sprite is a basic drawable leaf node wrapping an ebiten.Image. It pivots
// around its own local origin (center of the image), matching RectShape's
// convention so a CollisionShape child lines up with the visual without
// extra offset math.
type Sprite struct {
	BaseNode
	Image *ebiten.Image
	Alpha float64 // opacity in [0,1]; 1 = opaque. Set by NewSprite, tweenable.
}

func NewSprite(img *ebiten.Image) *Sprite {
	return InitNode(&Sprite{Image: img, Alpha: 1})
}

// worldGeoM is a node's global transform as an ebiten matrix: scale, then
// rotate, then translate to position. Shared by every drawer (Sprite, Label,
// TileMapLayer) so the world part of the draw transform lives in one place. A
// drawer with a local offset (Sprite's center pivot, a tile's cell origin)
// Translates that first, then Concats this on top.
func worldGeoM(gt Transform) ebiten.GeoM {
	var g ebiten.GeoM

	g.Scale(gt.Scale.X, gt.Scale.Y)
	g.Rotate(gt.Rotation)
	g.Translate(gt.Position.X, gt.Position.Y)

	return g
}

func (s *Sprite) Draw(screen *ebiten.Image) {
	if s.Image == nil {
		return
	}

	gt := s.GlobalTransform()
	bounds := s.Image.Bounds()
	w, h := bounds.Dx(), bounds.Dy()

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(-float64(w)/2, -float64(h)/2) //nolint:mnd
	op.GeoM.Concat(worldGeoM(gt))
	op.ColorScale.ScaleAlpha(float32(s.Alpha))
	screen.DrawImage(s.Image, op)
}
