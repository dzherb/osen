package world

import (
	"embed"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// Puddle is a floor decal that mirrors nearby Reflective entities (players,
// enemies) and ripples them with a wobble shader. One node draws three layers:
// the flat water sprite, the reflections rendered into a scratch buffer and
// masked to the puddle's silhouette, then that buffer composited through the
// wobble shader. ponytail: a couple of fixed puddles per room for now; no
// pooling, no animated ripple spawning -- add when levels need real layout.
type Puddle struct {
	engine.BaseNode

	Alpha float64 // overall opacity in [0,1]; 1 = opaque. Tweenable.

	img *ebiten.Image // flat water sprite (puddle.png)
	buf *ebiten.Image // scratch: reflections masked to the silhouette
	w   float64
	h   float64
	t   float64 // accumulated time, drives the wobble phase
}

// Reflection tuning. fade dims the mirror so it reads as water; amp/freq/speed
// shape the ripple (pixels of horizontal sway, sway per vertical pixel, phase
// per second). All knobs, not structure -- tweak to taste.
const (
	zPuddle = core.ZRoom + 1 // above the floor (-10), below walls/entities

	reflectFade = 0.45
	wobbleAmp   = 1.5
	wobbleFreq  = 0.25
)

//go:embed assets/puddle.png
var puddleAssets embed.FS //nolint:gochecknoglobals

var (
	puddleImg    *ebiten.Image  //nolint:gochecknoglobals // decoded once, shared
	puddleShader *ebiten.Shader //nolint:gochecknoglobals // compiled once, shared
)

func NewPuddle() *Puddle {
	if puddleImg == nil {
		puddleImg = engine.MustLoadImage(puddleAssets, "assets/puddle.png")
		puddleShader = mustWobbleShader()
	}

	b := puddleImg.Bounds()
	p := engine.InitNode(&Puddle{
		Alpha: .9,
		img:   puddleImg,
		buf:   ebiten.NewImage(b.Dx(), b.Dy()),
		w:     float64(b.Dx()),
		h:     float64(b.Dy()),
	})
	p.SetZIndex(zPuddle)
	p.SetName("Puddle")

	return p
}

func (p *Puddle) Update(dt float64) { p.t += dt }

func (p *Puddle) Draw(screen *ebiten.Image) {
	pgt := p.GlobalTransform() // screen space during draw (camera baked in)

	// Layer 1: the flat water sprite, centre-pivoted like every Sprite.
	base := &ebiten.DrawImageOptions{}
	base.GeoM.Translate(-p.w/2, -p.h/2)
	base.GeoM.Concat(geomFrom(pgt))
	base.ColorScale.ScaleAlpha(float32(p.Alpha))
	screen.DrawImage(p.img, base)

	// Layer 2: mirror every Reflective into the buffer (puddle-local space).
	p.buf.Clear()
	eachReflective(rootOf(p), func(r core.Reflective) {
		img, sgt, alpha := r.ReflectImage()
		if img == nil || alpha <= 0 {
			return
		}

		ib := img.Bounds()
		iw, ih := float64(ib.Dx()), float64(ib.Dy())

		// Flying things (projectiles) mirror about a ground line below the
		// sprite, not its bottom edge, so the reflection reads as detached.
		lift := 0.0
		if l, ok := r.(core.ReflectLifter); ok {
			lift = l.ReflectLift()
		}

		cx, cy, feetY := reflectPlace(pgt, sgt, p.w, p.h, ih, lift)

		// Draw at the sprite's scale RELATIVE to the puddle: both carry the
		// shared camera zoom during draw, so dividing cancels it -- the composite
		// (geomFrom(pgt)) reapplies zoom once, matching the real sprite.
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(-iw/2, -ih/2)
		op.GeoM.Scale(sgt.Scale.X/pgt.Scale.X, sgt.Scale.Y/pgt.Scale.Y)
		op.GeoM.Rotate(sgt.Rotation - pgt.Rotation)
		op.GeoM.Translate(cx, cy)
		op.GeoM.Scale(1, -1)          // flip vertically...
		op.GeoM.Translate(0, 2*feetY) // ...about the feet line
		op.ColorScale.ScaleAlpha(float32(alpha * reflectFade * p.Alpha))
		p.buf.DrawImage(img, op)
	})

	// Clip the reflections to the puddle's shape: keep buffer pixels only where
	// the water sprite is opaque (DestinationIn = dst.a *= src.a).
	mask := &ebiten.DrawImageOptions{Blend: ebiten.BlendDestinationIn}
	p.buf.DrawImage(p.img, mask)

	// Layer 3: composite the masked reflections through the wobble shader.
	sop := &ebiten.DrawRectShaderOptions{}
	sop.Images[0] = p.buf
	sop.Uniforms = map[string]any{
		"Time": float32(p.t),
		"Amp":  float32(wobbleAmp),
		"Freq": float32(wobbleFreq),
	}
	sop.Blend = ebiten.BlendSourceOver
	sop.GeoM.Translate(-p.w/2, -p.h/2)
	sop.GeoM.Concat(geomFrom(pgt))
	screen.DrawRectShader(int(p.w), int(p.h), puddleShader, sop)
}

// reflectPlace maps a reflected sprite into the puddle's local buffer. It
// returns the sprite centre in buffer pixels and the feet line to mirror about:
// the sprite's bottom edge (its ground contact) pushed down by lift world units
// for things that fly. Pure geometry, unit-tested.
func reflectPlace(
	pgt, sgt engine.Transform,
	bufW, bufH, imgH, lift float64,
) (cx, cy, feetY float64) {
	// Unapply removes the puddle's transform AND the shared camera (both sprite
	// and puddle carry it during draw), leaving an offset from the puddle centre
	// in world units -- zoom-correct and lag-free.
	local := pgt.Unapply(sgt.Position)
	cx = bufW/2 + local.X
	cy = bufH/2 + local.Y

	// Sprite height in buffer-local units: strip the shared camera zoom (in
	// pgt.Scale) so the feet line doesn't drift outward as the player zooms.
	relScaleY := sgt.Scale.Y / pgt.Scale.Y
	feetY = cy + imgH*relScaleY/2 + lift

	return cx, cy, feetY
}

// geomFrom builds the same world->screen matrix Sprite.Draw uses (scale, rotate,
// translate), so the puddle and its reflections sit exactly where a sprite would.
func geomFrom(t engine.Transform) ebiten.GeoM {
	var g ebiten.GeoM

	g.Scale(t.Scale.X, t.Scale.Y)
	g.Rotate(t.Rotation)
	g.Translate(t.Position.X, t.Position.Y)

	return g
}

// rootOf climbs to the tree root so the puddle can scan the whole scene for
// Reflective nodes -- the engine's "systems walk the tree" idiom, no registry.
func rootOf(n engine.Node) engine.Node {
	for n.Parent() != nil {
		n = n.Parent()
	}

	return n
}

func eachReflective(n engine.Node, fn func(core.Reflective)) {
	if r, ok := n.(core.Reflective); ok {
		fn(r)
	}

	for _, c := range n.Children() {
		eachReflective(c, fn)
	}
}

// wobbleSrc is the Kage shader: sample the reflection buffer with a per-row
// horizontal sway, so the mirror ripples like water. Single image, so no
// multi-source origin math; the mask is already baked into the buffer.
const wobbleSrc = `//kage:unit pixels
package main

var Time float
var Amp float
var Freq float

func Fragment(_ vec4, src vec2, _ vec4) vec4 {
	off := sin(Time*` + wobbleSpeedStr + `+src.y*Freq) * Amp
	return imageSrc0At(src + vec2(off, 0.0))
}
`

const wobbleSpeedStr = "2.0" // wobbleSpeed, inlined into the shader source

func mustWobbleShader() *ebiten.Shader {
	s, err := ebiten.NewShader([]byte(wobbleSrc))
	if err != nil {
		panic(err)
	}

	return s
}
