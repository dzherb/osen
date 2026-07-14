package level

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

	ripples []ripple                      // footstep wakes left by entities walking through
	tracks  map[core.Reflective]footTrack // per-entity gait, so each walker steps on its own rhythm
}

// ripple is one footstep wake in puddle-local buffer pixels. It ages, expands
// into a ring (in the shader) and fades out; a walking entity leaves a trail of
// them, a standing one stacks concentric rings.
type ripple struct {
	x, y, age float64
}

// footTrack is one entity's gait over this puddle: its last foot point and the
// distance walked toward the next step. Per entity (not a shared puddle timer),
// so several walkers don't splash in lockstep -- each accumulates its own path.
type footTrack struct {
	feet engine.Vector2
	dist float64 // world px walked since the last step; a step fires every stepDist
}

// Reflection tuning. fade dims the mirror so it reads as water; amp/freq/speed
// shape the ripple (pixels of horizontal sway, sway per vertical pixel, phase
// per second). All knobs, not structure -- tweak to taste.
const (
	zPuddle = core.ZRoom + 1 // above the floor (-10), below walls/entities

	reflectFade = 0.45
	wobbleAmp   = 1.5
	wobbleFreq  = 0.25

	// puddleRefW is the CALIBRATION width the shader's pixel constants (Freq/Amp,
	// ring radius/width/displacement) were eyeballed against -- not a structural
	// tie to any one sprite. Everything spatial in the shader lives in buffer px,
	// so res = p.w/puddleRefW rescales those constants. Because p.w also sets the
	// buffer size AND the draw scale, it cancels out: ripples always render as a
	// fixed FRACTION of the puddle's world size (c.z*34/puddleRefW of the width).
	// So size variations scale for free -- a bigger sprite gets proportionally
	// bigger ripples, looking identical -- and this survives the future
	// worldSize/artPx switch too (the art resolution cancels, ripples track world
	// size, not texel count). Change puddleRefW only to re-tune the overall
	// ripple-to-puddle ratio. Width, not height: fixed aspect, one scalar covers both.
	puddleRefW = 323.0

	maxRipples = 12                // must match `maxRipples` in the shader source
	rippleLife = 1.2               // seconds a wake lasts; must match rippleLife in shader
	stepDist   = 46.0 * core.Scale // world px a foot travels between footstep wakes
)

//go:embed assets/puddle.png
var puddleAssets embed.FS //nolint:gochecknoglobals

var (
	puddleImg    *ebiten.Image  //nolint:gochecknoglobals // decoded once, shared
	puddleShader *ebiten.Shader //nolint:gochecknoglobals // compiled once, shared
	puddleMask   []bool         //nolint:gochecknoglobals // opaque silhouette, row-major w*h
)

func NewPuddle() *Puddle {
	if puddleImg == nil {
		puddleImg = engine.MustLoadImage(puddleAssets, "assets/puddle.png")
		puddleShader = mustWobbleShader()
		puddleMask = buildMask(puddleImg)
	}

	b := puddleImg.Bounds()
	p := engine.InitNode(&Puddle{
		Alpha:  .9,
		img:    puddleImg,
		buf:    ebiten.NewImage(b.Dx(), b.Dy()),
		w:      float64(b.Dx()),
		h:      float64(b.Dy()),
		tracks: map[core.Reflective]footTrack{},
	})
	p.SetZIndex(zPuddle)
	p.SetName("Puddle")

	// Native scale (1): 1 art px = 1 world unit, same convention as the sprites, so
	// the puddle is roughly sprite-sized (the art is 323x93). Unlike the floor/walls
	// it is NOT scaled by core.Scale -- that upscaled the fixed-size art and left it
	// low-detail; keep it crisp and redraw larger art later if a bigger puddle is
	// wanted. Buffer/ripples/shader all live in this art-pixel space.

	return p
}

func (p *Puddle) Update(dt float64) {
	if core.Headless {
		return // wakes and splashes are client-only decoration
	}

	p.t += dt
	p.ageRipples(dt)
	refreshReflectors(p) // gathered once per frame, shared by every puddle

	// Leave a footstep wake (and splash) every stepDist px each grounded entity
	// walks across the water -- accumulated PER ENTITY, so multiple walkers step
	// on their own rhythm instead of a shared puddle cadence. A hash-of-id phase
	// offset staggers even two entities that start walking together. One wake per
	// entity (its first grounded piece), so a blood burst's flecks don't flood
	// the ripple budget.
	pgt := p.GlobalTransform()
	// Rebuilt every frame from the entities actually over the puddle, so one that
	// walks away (or dies) simply drops out -- tracks never accumulates.
	seen := make(map[core.Reflective]footTrack, len(p.tracks))

	for _, r := range reflectors {
		done := false

		r.EachReflection(func(rf core.Reflection) {
			if done || rf.Image == nil || rf.Alpha <= 0 || rf.Lift > 0 {
				return
			}

			ih := float64(rf.Image.Bounds().Dy())

			x, y, ok := rippleAt(pgt, rf.Transform, p.w, p.h, ih, rf.Origin.Y)
			if !ok {
				return
			}

			done = true
			cur := engine.Vector2{X: x, Y: y}

			tr, tracked := p.tracks[r]
			if tracked {
				// cur/feet are in buffer px; scale to WORLD units so the step cadence
				// (stepDist, world units) is independent of the puddle's node scale.
				tr.dist += cur.Sub(tr.feet).Length() * pgt.Scale.X
			} else if n, ok := r.(engine.Node); ok {
				tr.dist = stepPhase(n) // desync fresh walkers
			}

			tr.feet = cur

			if tr.dist >= stepDist {
				if p.inside(x, y) { // skip the sprite's transparent corners
					p.addRipple(x, y)
					p.spawnSplash(pgt, x, y)
				}

				tr.dist -= stepDist // consume the step either way, so the rhythm holds
			}

			seen[r] = tr
		})
	}

	p.tracks = seen
}

// stepPhase spreads entities' first step over [0, stepDist) by a hash of their
// node id, so walkers that enter the puddle on the same frame don't sync up.
func stepPhase(n engine.Node) float64 {
	return core.HashFrac01(uint64(n.ID())) * stepDist
}

// maskAt samples a row-major opaque-silhouette bitmap. Out-of-bounds is "not
// inside". Pure, unit-tested.
func maskAt(mask []bool, w, h int, x, y float64) bool {
	ix, iy := int(x), int(y)
	if ix < 0 || iy < 0 || ix >= w || iy >= h {
		return false
	}

	return mask[iy*w+ix]
}

// buildMask reads the puddle sprite's alpha once into a silhouette bitmap: true
// where the water is (near-)opaque. GPU read-back, but it happens a single time
// when the shared sprite loads.
func buildMask(img *ebiten.Image) []bool {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	mask := make([]bool, w*h)

	for y := range h {
		for x := range w {
			_, _, _, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			mask[y*w+x] = a > 0x8000 // half-alpha: skip anti-aliased fringe
		}
	}

	return mask
}

// rippleAt returns the footstep point in buffer pixels for an entity, and
// whether its FEET (not its centre) are over the puddle: a tall sprite can stand
// with its body above the water but its feet in it, and that should still splash.
// Pure geometry (reuses reflectPlace), unit-tested; inside() then refines the
// rect to the actual silhouette.
func rippleAt(pgt, sgt engine.Transform, w, h, imgH, originY float64) (x, y float64, ok bool) {
	cx, _, feetY := reflectPlace(pgt, sgt, w, h, imgH, originY, 0)
	if cx < 0 || cx > w || feetY < 0 || feetY > h {
		return 0, 0, false // the feet aren't over the puddle
	}

	return cx, feetY, true
}

func (p *Puddle) Draw(screen *ebiten.Image) {
	pgt := p.GlobalTransform() // screen space during draw (camera baked in)

	// Layer 1: the flat water sprite, centre-pivoted like every Sprite.
	base := &ebiten.DrawImageOptions{}
	base.GeoM.Translate(-p.w/2, -p.h/2)
	base.GeoM.Concat(geomFrom(pgt))
	base.ColorScale.ScaleAlpha(float32(p.Alpha))
	screen.DrawImage(p.img, base)

	// Layer 2: mirror every Reflective into the buffer (puddle-local space). An
	// entity emits one piece (its sprite) or many (a blood burst's flecks).
	p.buf.Clear()

	for _, r := range reflectors {
		r.EachReflection(func(rf core.Reflection) {
			if rf.Image == nil || rf.Alpha <= 0 {
				return
			}

			ib := rf.Image.Bounds()
			iw, ih := float64(ib.Dx()), float64(ib.Dy())
			sgt := rf.Transform
			cx, cy, feetY := reflectPlace(pgt, sgt, p.w, p.h, ih, rf.Origin.Y, rf.Lift)

			// Cull entities whose mirror can't touch this puddle's silhouette (the
			// common case with rooms full of far-off puddles): the reflection sits
			// around rc = 2*feetY-cy, so test that box (generous iw/ih margin, so it
			// never pops) against the buffer. Keeps distant puddles nearly free.
			rc := 2*feetY - cy
			if cx+iw < 0 || cx-iw > p.w || rc+ih < 0 || rc-ih > p.h {
				return
			}

			// Draw at the sprite's scale RELATIVE to the puddle: both carry the
			// shared camera zoom during draw, so dividing cancels it -- the
			// composite (geomFrom(pgt)) reapplies zoom once, matching the sprite.
			op := &ebiten.DrawImageOptions{}
			op.GeoM.Translate(-rf.Origin.X, -rf.Origin.Y) // same origin Sprite.Draw uses
			op.GeoM.Scale(sgt.Scale.X/pgt.Scale.X, sgt.Scale.Y/pgt.Scale.Y)
			op.GeoM.Rotate(sgt.Rotation - pgt.Rotation)
			op.GeoM.Translate(cx, cy)
			op.GeoM.Scale(1, -1)          // flip vertically...
			op.GeoM.Translate(0, 2*feetY) // ...about the feet line
			op.ColorScale.ScaleAlpha(float32(rf.Alpha))
			p.buf.DrawImage(rf.Image, op)
		})
	}

	reflectorsFresh = false // end of a puddle's draw: let next frame regather

	// Clip the reflections to the puddle's shape: keep buffer pixels only where
	// the water sprite is opaque (DestinationIn = dst.a *= src.a).
	mask := &ebiten.DrawImageOptions{Blend: ebiten.BlendDestinationIn}
	p.buf.DrawImage(p.img, mask)

	// Layer 3: composite the masked reflections through the wobble shader, which
	// also rings the footstep wakes -- distorting the reflection along the trail
	// and lightening the water surface (clipped to the silhouette via Images[1]).
	rip := make([]float32, maxRipples*4)
	for i, r := range p.ripples {
		rip[i*4], rip[i*4+1], rip[i*4+2] = float32(r.x), float32(r.y), float32(r.age)
	}

	sop := &ebiten.DrawRectShaderOptions{}
	sop.Images[0] = p.buf
	sop.Images[1] = p.img
	// Scale the buffer-px constants to this sprite's resolution (res = p.w/
	// puddleRefW, inlined to keep Draw under funlen), so a bigger sprite doesn't
	// tighten the ripple or shrink the footstep wakes.
	sop.Uniforms = map[string]any{
		"Time":       float32(p.t),
		"Amp":        float32(wobbleAmp * p.w / puddleRefW),
		"Freq":       float32(wobbleFreq * puddleRefW / p.w),
		"Fade":       float32(reflectFade * p.Alpha),
		"Res":        float32(p.w / puddleRefW),
		"NumRipples": len(p.ripples),
		"Ripples":    rip,
	}
	sop.Blend = ebiten.BlendSourceOver
	sop.GeoM.Translate(-p.w/2, -p.h/2)
	sop.GeoM.Concat(geomFrom(pgt))
	screen.DrawRectShader(int(p.w), int(p.h), puddleShader, sop)
}

// inside reports whether a footstep point lands on the puddle's actual water
// silhouette (not just its bounding box), so splashes/wakes don't spawn in the
// transparent corners of the sprite.
func (p *Puddle) inside(x, y float64) bool {
	return maskAt(puddleMask, int(p.w), int(p.h), x, y)
}

// spawnSplash drops a short-lived droplet burst on the water at a footstep. It
// parents the burst to the scene (where the entities live), not the puddle, so
// its y-sorted DepthZ puts it in the same depth band as them -- a player can
// walk in front of or behind a splash, like any other prop.
func (p *Puddle) spawnSplash(pgt engine.Transform, x, y float64) {
	world := pgt.Apply(engine.Vector2{X: x - p.w/2, Y: y - p.h/2})

	s := NewSplash()
	s.Transform().Position = world
	s.SetZIndex(core.DepthZ(world.Y))
	sceneOf(p).QueueAddChild(s)
}

func (p *Puddle) ageRipples(dt float64) {
	kept := p.ripples[:0]

	for _, r := range p.ripples {
		if r.age += dt; r.age < rippleLife {
			kept = append(kept, r)
		}
	}

	p.ripples = kept
}

func (p *Puddle) addRipple(x, y float64) {
	if len(p.ripples) >= maxRipples {
		p.ripples = p.ripples[1:] // drop the oldest to make room
	}

	p.ripples = append(p.ripples, ripple{x: x, y: y})
}

// reflectPlace maps a reflected sprite into the puddle's local buffer. It
// returns the sprite centre in buffer pixels and the feet line to mirror about:
// the sprite's bottom edge (its ground contact) pushed down by lift world units
// for things that fly. Pure geometry, unit-tested.
func reflectPlace(
	pgt, sgt engine.Transform,
	bufW, bufH, imgH, originY, lift float64,
) (cx, cy, feetY float64) {
	// Unapply removes the puddle's transform AND the shared camera (both sprite
	// and puddle carry it during draw), leaving an offset from the puddle centre
	// in world units -- zoom-correct and lag-free.
	local := pgt.Unapply(sgt.Position)
	cx = bufW/2 + local.X
	cy = bufH/2 + local.Y

	// The feet are the image's bottom edge, which sits (imgH - originY) px below
	// the origin the sprite is drawn about -- 0 for art already standing on its
	// ground point, half a height for centre-origin art. Strip the shared camera
	// zoom (in pgt.Scale) so the line doesn't drift outward as the player zooms.
	relScaleY := sgt.Scale.Y / pgt.Scale.Y
	feetY = cy + (imgH-originY)*relScaleY + lift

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

// sceneOf climbs to the current Scene -- the ancestor that is a direct child of
// SceneManager.Root (whose own parent is nil). Entities are attached there, so
// splashes must parent here (not the Root) to share the entities' depth band.
func sceneOf(n engine.Node) engine.Node {
	for n.Parent() != nil && n.Parent().Parent() != nil {
		n = n.Parent()
	}

	return n
}

// reflectors is the scene's Reflective set, gathered once per frame and shared
// by every puddle: 12 puddles no longer each walk the whole tree twice a frame.
// The first puddle to Update rebuilds it; the last to Draw clears the freshness
// flag so the next frame regathers. Package-global rather than a manager node
// threaded through room construction -- safe because puddles are client-only
// (Headless rooms make none), so one running game touches it at a time.
var (
	reflectors      []core.Reflective //nolint:gochecknoglobals
	reflectorsFresh bool              //nolint:gochecknoglobals
)

func refreshReflectors(from engine.Node) {
	if reflectorsFresh {
		return
	}

	reflectors = reflectors[:0]

	collectReflectors(rootOf(from))

	reflectorsFresh = true
}

func collectReflectors(n engine.Node) {
	if r, ok := n.(core.Reflective); ok {
		reflectors = append(reflectors, r)
	}

	for _, c := range n.Children() {
		collectReflectors(c)
	}
}

// wobbleSrc is the Kage shader: sample the reflection buffer with a per-row
// horizontal sway, so the mirror ripples like water. Single image, so no
// multi-source origin math; the mask is already baked into the buffer.
const wobbleSrc = `//kage:unit pixels
package main

const maxRipples = 12  // must match maxRipples in puddle.go
const rippleLife = 1.2 // seconds; must match rippleLife in puddle.go

var Time float
var Amp float
var Freq float
var Fade float
var Res float // buffer resolution / puddleRefW; scales the pixel constants below
var NumRipples int
var Ripples [maxRipples]vec4 // x, y = buffer px; z = age seconds

func Fragment(_ vec4, src vec2, _ vec4) vec4 {
	off := sin(Time*` + wobbleSpeedStr + `+src.y*Freq) * Amp
	disp := vec2(off, 0.0)
	bright := 0.0

	// Each footstep wake is an expanding ring: push the reflection sample away
	// from its centre (distorts the mirror) and brighten the ring (visible trail).
	for i := 0; i < maxRipples; i++ {
		if i < NumRipples {
			c := Ripples[i]
			fade := max(1.0-c.z/rippleLife, 0.0)
			d := distance(src, c.xy)
			r := c.z * 34.0 * Res                          // ring radius grows at 34 px/s (buffer-relative)
			ring := exp(-(d-r) * (d-r) / (50.0*Res*Res)) // ~5px-wide gaussian ring, buffer-relative
			disp += (src-c.xy) / (d+0.001) * ring * fade * 3.5 * Res
			bright += ring * fade
		}
	}

	col := imageSrc0At(src+disp) * Fade
	// Clip the surface highlight to the puddle shape (Images[1] = water sprite).
	m := imageSrc1At(src - imageSrc0Origin() + imageSrc1Origin()).a

	return col + vec4(bright*0.5)*m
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
