package engine

import (
	"github.com/hajimehoshi/ebiten/v2"
)

// Sprite is a basic drawable leaf node wrapping an ebiten.Image.
//
// Origin is the point of the IMAGE that lands on the node's position -- the art
// declares where its logical centre is (a character's feet, a rat's body rather
// than its tail) instead of every caller doing offset math on the sprite's local
// position. Scale and rotation happen about it too, so a bottom-origin sprite
// squashes upward off the floor for free.
type Sprite struct {
	BaseNode
	Image *ebiten.Image
	Alpha float64 // opacity in [0,1]; 1 = opaque. Set by NewSprite, tweenable.

	// Origin is in IMAGE PIXELS from the top-left, like GameMaker's sprite
	// origin: {w/2, h/2} (what NewSprite sets, the image centre) is the default,
	// {w/2, h} the bottom edge. Pixels, not fractions, because art of a different
	// aspect ratio puts its centre somewhere a fraction can't name -- and it's
	// the number an art tool (or, later, a sprite metadata file) hands you.
	//
	// It is NOT recomputed when Image changes: swap in a frame of a different
	// size and the origin is still whatever you set. That's the point (every
	// frame of a walk cycle shares one origin), but it means art that changes
	// size mid-life -- an enemy dropping to a corpse image -- re-sets it.
	Origin Vector2
}

func NewSprite(img *ebiten.Image) *Sprite {
	return InitNode(&Sprite{Image: img, Alpha: 1, Origin: CenterOrigin(img)})
}

// CenterOrigin is img's middle -- the default Origin, and the one to re-set
// after swapping in art of another size that should stay centred.
func CenterOrigin(img *ebiten.Image) Vector2 {
	if img == nil {
		return Vector2{}
	}

	b := img.Bounds()

	return Vector2{X: float64(b.Dx()) / 2, Y: float64(b.Dy()) / 2} //nolint:mnd
}

// BottomOrigin is the middle of img's bottom edge -- what a top-down game wants
// for art that stands on the floor and whose size it doesn't want to hardcode
// (a generated block, an item's icon).
func BottomOrigin(img *ebiten.Image) Vector2 {
	if img == nil {
		return Vector2{}
	}

	b := img.Bounds()

	return Vector2{X: float64(b.Dx()) / 2, Y: float64(b.Dy())} //nolint:mnd
}

// worldGeoM is a node's global transform as an ebiten matrix: scale, then
// rotate, then translate to position. Shared by every drawer (Sprite, Label,
// TileMapLayer) so the world part of the draw transform lives in one place. A
// drawer with a local offset (Sprite's origin, a tile's cell origin) Translates
// that first, then Concats this on top.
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

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(-s.Origin.X, -s.Origin.Y)
	op.GeoM.Concat(worldGeoM(s.GlobalTransform()))
	op.ColorScale.ScaleAlpha(float32(s.Alpha))
	screen.DrawImage(s.Image, op)
}
