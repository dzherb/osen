package core

import (
	"image"
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Ground shadows: a soft dark ellipse under every entity that casts one (see
// Shadower). ONE ShadowLayer node draws them all, because the alpha of one
// shadow must not pile onto another where they overlap -- two entities standing
// together should cast one flat pool, not a double-dark patch. The layer draws
// each ellipse into an offscreen buffer with a MAX blend (a pixel keeps the
// darkest ellipse touching it, never the sum), then composites that buffer over
// the scene once at ShadowAlpha. Per-entity child shadows would stack; this
// can't. Mirrors LightLayer's "one compositor, walk the tree" shape.

const (
	// ShadowAlpha is how dark a fully-covered shadow pixel gets (0 = none).
	ShadowAlpha = 0.1
	// shadowWidthMul sizes the ellipse relative to the sprite width the caster
	// reports -- a touch wider than the body so the feet sit inside it.
	shadowWidthMul = 1.15
	// shadowFlatten is the ellipse's height/width: a squashed disc read as
	// ground, not a ball.
	shadowFlatten = 0.42
	// shadowInner is where the stamp's solid core ends and the soft rim begins,
	// in normalised radius [0,1]. Below it the ellipse is fully opaque.
	shadowInner = 0.8
)

// ZShadow is the single z the shadow layer draws at: above the floor, puddles,
// and other decor (a small band around 0) but below every living entity's
// DepthZ (~depthBase), so entities always draw over their own shadow.
const ZShadow = depthBase / 2

// ZWall is where room border walls draw once lifted out of their (atomically
// drawn) room subtree to the scene: above ZShadow so a wall occludes a shadow
// cast at its base instead of the shadow painting over it, yet below every
// entity's DepthZ so entities still always draw in front of walls. Collision is
// unaffected -- the world walks the whole tree regardless of parenting.
const ZWall = depthBase * 3 / 4

// Shadower is any entity that casts a ground shadow (players, enemies, their
// projectiles, pickups). Shadow returns just the ellipse width in world units;
// return 0 to skip the shadow this frame (dead, ghost, off).
//
// There is no offset to pass: a node's origin IS its ground point (see
// elevation.go), so the shadow always centres on it. That's the whole reason a
// flying thing reads as flying -- its SPRITE lifts by Z while the shadow stays
// down here on the floor with the collision.
//
// ponytail: the ellipse doesn't shrink or fade with altitude. The sprite/shadow
// gap already sells the height; add a Z-scale in shadowRect if a high flyer ever
// looks wrong.
type Shadower interface {
	engine.Node
	Shadow() (width float64)
}

// ShadowLayer composites every Shadower's ellipse over the scene in one pass.
// Add ONE to a scene at ZShadow (the view path only -- shadows are cosmetic, so
// the headless server never builds one).
type ShadowLayer struct {
	engine.BaseNode

	buf   *ebiten.Image // per-frame accumulator; max-blended so overlaps don't darken
	stamp *ebiten.Image // one soft ellipse, scaled per caster
}

// NewShadowLayer returns a shadow compositor placed at ZShadow.
func NewShadowLayer() *ShadowLayer {
	l := engine.InitNode(&ShadowLayer{})
	l.SetZIndex(ZShadow)
	l.SetName("Shadows")

	return l
}

func (l *ShadowLayer) Draw(screen *ebiten.Image) {
	w, h := screen.Bounds().Dx(), screen.Bounds().Dy()
	if l.buf == nil || l.buf.Bounds().Dx() != w || l.buf.Bounds().Dy() != h {
		l.buf = ebiten.NewImage(w, h)
	}

	if l.stamp == nil {
		l.stamp = newShadowStamp()
	}

	l.buf.Clear()

	stampW := float64(l.stamp.Bounds().Dx())
	stampH := float64(l.stamp.Bounds().Dy())

	for _, s := range Collect[Shadower](Root(l), nil) {
		width := s.Shadow()
		if width <= 0 {
			continue
		}

		cx, cy, ew, eh := shadowRect(s.GlobalTransform(), width)
		if cx+ew/2 < 0 || cx-ew/2 > float64(w) || cy+eh/2 < 0 || cy-eh/2 > float64(h) {
			continue // off-screen
		}

		op := &ebiten.DrawImageOptions{Blend: blendMaxAlpha}
		op.GeoM.Translate(-stampW/2, -stampH/2)
		op.GeoM.Scale(ew/stampW, eh/stampH)
		op.GeoM.Translate(cx, cy)
		l.buf.DrawImage(l.stamp, op)
	}

	op := &ebiten.DrawImageOptions{}
	op.ColorScale.ScaleAlpha(ShadowAlpha)
	screen.DrawImage(l.buf, op)
}

// shadowRect turns a caster's screen-space transform and reported size into the
// ellipse's centre and screen dimensions. The ellipse centres on the node origin
// (its ground point); camera zoom, baked into the draw-time Scale, sizes it.
// Pure, so the placement math is unit-tested without a GPU.
func shadowRect(g engine.Transform, width float64) (cx, cy, ew, eh float64) {
	ew = width * shadowWidthMul * g.Scale.X
	eh = ew * shadowFlatten

	return g.Position.X, g.Position.Y, ew, eh
}

// blendMaxAlpha keeps the DARKEST ellipse at each pixel instead of adding them:
// out = max(src, dst) per channel. The stamp is premultiplied black (rgb 0, so
// max leaves rgb 0), and its alpha is the coverage -- so overlapping shadows
// take the higher coverage, never the sum. This is the whole "shadows don't
// stack" guarantee.
var blendMaxAlpha = ebiten.Blend{ //nolint:gochecknoglobals
	BlendFactorSourceRGB:        ebiten.BlendFactorOne,
	BlendFactorSourceAlpha:      ebiten.BlendFactorOne,
	BlendFactorDestinationRGB:   ebiten.BlendFactorOne,
	BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
	BlendOperationRGB:           ebiten.BlendOperationMax,
	BlendOperationAlpha:         ebiten.BlendOperationMax,
}

// newShadowStamp bakes the one soft black ellipse every shadow is scaled from:
// opaque core out to shadowInner, smooth feather to zero at the rim. Built off
// the headless server (Draw never runs there).
func newShadowStamp() *ebiten.Image {
	const w, h = 96, 48

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w)/2, float64(h)/2

	for y := range h {
		for x := range w {
			u := (float64(x) + 0.5 - cx) / cx
			v := (float64(y) + 0.5 - cy) / cy
			a := shadowStampAlpha(u, v)
			img.SetRGBA(x, y, color.RGBA{A: uint8(a * math.MaxUint8)})
		}
	}

	return ebiten.NewImageFromImage(img)
}

// shadowStampAlpha is the stamp's coverage at normalised offset (u,v) from the
// ellipse centre (edge at radius 1): 1 in the core, feathering to 0 at the rim.
// CPU reference for the baked stamp, so the profile is testable without a GPU.
func shadowStampAlpha(u, v float64) float64 {
	return 1 - smoothstep(shadowInner, 1, math.Hypot(u, v))
}

// smoothstep is the standard Hermite ramp: 0 below edge0, 1 above edge1, smooth
// between.
func smoothstep(edge0, edge1, x float64) float64 {
	t := math.Min(math.Max((x-edge0)/(edge1-edge0), 0), 1)

	return t * t * (3 - 2*t)
}
