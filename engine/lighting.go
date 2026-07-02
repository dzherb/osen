package engine

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// Lighting is a 2D "lightmap" system in the style of Stardew Valley (and Godot's
// CanvasModulate + Light2D): a scene is drawn normally, then a dark ambient wash
// with bright coloured pockets punched out by light sources is multiplied over
// it. It is cheap (one shader pass a frame) and looks warm. No shadows: light
// passes through everything (occlusion is a separate concern).
//
// Two node types cooperate, found by walking the tree each frame (the engine's
// "no registry" idiom):
//
//   - Light  -- a source. Parent one to a torch, a spell, or the player. It
//     draws nothing itself; it just marks a spot to brighten.
//   - LightLayer -- the compositor. Add ONE to a scene, at a z-index above the
//     world but below the HUD. Everything drawn before it is lit; the HUD, drawn
//     after, is untouched -- which is how "affect every pixel except the HUD"
//     falls out for free from the existing z-ordered DrawTree.
//
// Lights combine additively and clamp, so two campfires side by side reinforce
// each other and saturate toward white rather than doubling into a blown-out
// blob -- the "complement, don't stack" behaviour you want.
//
// # Smooth gradients (no banding)
//
// The falloff is evaluated ANALYTICALLY per pixel inside the composite shader,
// in float, and the only quantization in the whole pipeline is the final 8-bit
// write, dithered right before it. There is deliberately no intermediate
// lightmap texture: every earlier design that rendered the gradient into an
// 8-bit buffer (a pre-rendered radial brush, stamped and scaled into a
// screen-sized lightmap) banded no matter how it was dithered -- the 8-bit
// store quantizes the ramp, bilinear scaling smears the dither into blotches
// and radial streaks, and the information the output dither needs is already
// gone. Float from falloff to output, quantize once: that is the whole fix.
//
// # Glow (additive bloom)
//
// Multiply alone can only reveal the scene up to its original brightness, never
// past it -- correct for a dark cave, but a mana bolt should also glow brighter
// than its surroundings. Light.Glow adds an extra additive term on top of the
// multiply, so a source with Glow > 0 blooms. Leave it 0 for a plain reveal.

// Light emits a soft radial glow of Color, reaching Radius world units, scaled
// by Intensity. It is a plain node with no Draw of its own: a LightLayer in the
// same tree gathers every enabled Light each frame and composites them. Because
// it reads its GlobalTransform (screen space during draw, camera baked in),
// parenting it to a moving node makes the light follow, and camera zoom scales
// its reach automatically.
//
// Turn one off with Enabled=false; flicker or fade it by animating Intensity or
// Radius from an Update (a campfire is Intensity wobbling around 1).
type Light struct {
	BaseNode

	// Color is the hue of the glow; alpha is ignored. A campfire is a warm
	// orange, a mana bolt an icy blue, a plain torch near-white.
	Color color.Color
	// Radius is the reach in world units (screen pixels at zoom 1).
	Radius float64
	// Intensity scales brightness, nominally 1. Above 1 pushes the core to
	// saturate sooner (a bright pocket); below 1 dims it. Drive it for pulses.
	Intensity float64
	// Glow adds an additive bloom on top of the multiply reveal: 0 (default)
	// only reveals the scene, >0 makes the source shine brighter than its
	// surroundings. A subtle 0.15 warms a fire's core; 0.6+ makes magic pop.
	Glow float64
	// Enabled gates the light without detaching it.
	Enabled bool
}

// NewLight returns an enabled light of the given colour and reach at intensity 1
// with no bloom.
func NewLight(c color.Color, radius float64) *Light {
	return InitNode(&Light{Color: c, Radius: radius, Intensity: 1, Enabled: true})
}

const (
	// maxShaderLights is the shader's uniform-array size; it must match
	// maxLights in compositeSrc. Only lights whose circle touches the screen
	// count, so it bounds on-screen sources, not the scene.
	// ponytail: extras past the cap are dropped silently; sort by screen
	// coverage first if a scene ever legitimately exceeds it.
	maxShaderLights = 32
	vec4Size        = 4
	// maxLightScale caps one source's colour-scale so a runaway Intensity can't
	// dominate; overlap accumulation and the final clamp handle brightness anyway.
	maxLightScale = 4
	// ditherAmp is the output dither amplitude: hash-0.5 spans [-0.5,0.5], so
	// 2/255 gives +-1 of a /255 level -- enough to fully scatter 8-bit banding,
	// small enough to read as imperceptible grain.
	ditherAmp = 2.0 / 255
)

// LightLayer composites every Light in the tree over whatever has already been
// drawn this frame, in one float shader pass. Add it to a scene at a z-index
// above the world and below the HUD (see the package doc).
//
// Ambient is the level's base light -- the colour unlit pixels are pulled down
// to. It IS the "darkness level": white means full daylight (lights do nothing
// visible, so drop the layer entirely for lit levels); a dim grey is dusk; a
// deep blue is a cave, where lights carve the only bright spots. The darker the
// ambient, the more the level "collapses" toward that tint away from any light.
type LightLayer struct {
	BaseNode

	Ambient color.Color

	sceneBuf *ebiten.Image  // the drawn scene, copied out so the shader can read + rewrite it
	shader   *ebiten.Shader // float composite: scene*light + glow + dither
	lights   []float32      // uniform staging: per light x, y, radius, intensity
	colors   []float32      // uniform staging: per light r, g, b, glow
}

// NewLightLayer returns a compositor with the given ambient (darkness) colour.
func NewLightLayer(ambient color.Color) *LightLayer {
	return InitNode(&LightLayer{
		Ambient: ambient,
		shader:  mustCompositeShader(),
		lights:  make([]float32, maxShaderLights*vec4Size),
		colors:  make([]float32, maxShaderLights*vec4Size),
	})
}

func (l *LightLayer) Draw(screen *ebiten.Image) {
	w, h := screen.Bounds().Dx(), screen.Bounds().Dy()
	if l.sceneBuf == nil || l.sceneBuf.Bounds().Dx() != w || l.sceneBuf.Bounds().Dy() != h {
		l.sceneBuf = ebiten.NewImage(w, h)
	}

	n := l.collectLights(w, h)

	// One float pass over the scene: ambient + per-light falloff, multiply the
	// reveal, add bloom, dither, then quantize once. Copy the scene out first (a
	// shader can't read the image it writes). HUD nodes drawn after this (higher
	// z) are never touched.
	l.sceneBuf.DrawImage(screen, &ebiten.DrawImageOptions{Blend: ebiten.BlendCopy})

	ar, ag, ab, _ := l.Ambient.RGBA()

	op := &ebiten.DrawRectShaderOptions{Blend: ebiten.BlendCopy}
	op.Images[0] = l.sceneBuf
	op.Uniforms = map[string]any{
		"Ambient":   []float32{channel(ar), channel(ag), channel(ab)},
		"NumLights": n,
		"Lights":    l.lights,
		"Colors":    l.colors,
		"Amp":       float32(ditherAmp),
	}
	screen.DrawRectShader(w, h, l.shader, op)
}

// collectLights walks the tree and stages every visible light's position/radius
// (screen space, camera baked into GlobalTransform) and colour/glow into the
// uniform buffers, returning how many made the cut.
func (l *LightLayer) collectLights(w, h int) int {
	n := 0

	walk(rootOf(l), func(nd Node) {
		lt, ok := nd.(*Light)
		if !ok || !lt.Enabled || lt.Radius <= 0 || lt.Intensity <= 0 || n >= maxShaderLights {
			return
		}

		g := lt.GlobalTransform() // screen space during draw; Scale carries camera zoom
		radius := lt.Radius * g.Scale.X

		if !lightInView(g.Position, radius, float64(w), float64(h)) {
			return
		}

		r, gr, b, _ := lt.Color.RGBA()
		o := n * vec4Size
		l.lights[o+0] = float32(g.Position.X)
		l.lights[o+1] = float32(g.Position.Y)
		l.lights[o+2] = float32(radius)
		l.lights[o+3] = clampIntensity(lt.Intensity)
		l.colors[o+0] = channel(r)
		l.colors[o+1] = channel(gr)
		l.colors[o+2] = channel(b)
		l.colors[o+3] = float32(lt.Glow)
		n++
	})

	return n
}

// lightInView reports whether a light's screen-space circle touches the w x h
// screen rect (nearest-point test), so off-screen lights don't spend shader
// loop iterations or uniform slots.
func lightInView(center Vector2, radius, w, h float64) bool {
	nx := math.Min(math.Max(center.X, 0), w)
	ny := math.Min(math.Max(center.Y, 0), h)
	dx, dy := center.X-nx, center.Y-ny

	return dx*dx+dy*dy <= radius*radius
}

// channel converts one color.Color.RGBA() 16-bit channel to a [0,1] float.
func channel(v uint32) float32 {
	return float32(v) / math.MaxUint16
}

// clampIntensity keeps the per-light colour scale from going wild; the additive
// accumulation and final clamp handle "too bright" anyway, this just bounds one
// source's contribution to a sane range.
func clampIntensity(i float64) float32 {
	if i > maxLightScale {
		i = maxLightScale
	}

	return float32(i)
}

// lightFalloff maps squared normalised distance (0 at centre, 1 at the edge) to
// brightness in [0,1]: (1-d)^2 in the actual distance d -- bright core, soft
// rim, zero past the edge. It is the CPU reference for the shader's falloff
// (the two must match); the shader can't be unit-tested headless, this can.
func lightFalloff(d2 float64) float64 {
	if d2 >= 1 {
		return 0
	}

	f := 1 - math.Sqrt(d2) // 1 at centre -> 0 at edge, roughly constant slope

	return f * f
}

// compositeSrc evaluates ambient + every light's falloff per pixel, multiplies
// the result over the scene, adds the glow bloom, and dithers -- all in float,
// quantizing only once when it writes the result. That ordering is the whole
// point (see the package doc): no intermediate 8-bit buffer ever holds the
// gradient, so there is nothing to band.
//
// hash is the Hoskins hash12: it opens with fract(), so it stays well-distributed
// for ANY coordinate range. The classic fract(sin(dot(...))) noise silently
// degenerates here because src is in pixels (hundreds) and sin() of such large
// args loses GPU precision to a near constant (i.e. no dither at all). Static in
// pixel space, so no frame shimmer.
const compositeSrc = `//kage:unit pixels
package main

const maxLights = 32

var Ambient vec3
var NumLights int
var Lights [maxLights]vec4 // x, y = screen px; z = radius px; w = intensity
var Colors [maxLights]vec4 // rgb = colour; w = glow strength
var Amp float

func hash(p vec2) float {
	p3 := fract(vec3(p.x, p.y, p.x) * 0.1031)
	p3 += vec3(dot(p3, p3.yzx + vec3(33.33)))
	return fract((p3.x + p3.y) * p3.z)
}

func Fragment(_ vec4, src vec2, _ vec4) vec4 {
	scene := imageSrc0At(src)
	p := src - imageSrc0Origin()

	light := Ambient
	glow := vec3(0)
	for i := 0; i < maxLights; i++ {
		if i < NumLights {
			l := Lights[i]
			f := max(1-distance(p, l.xy)/l.z, 0)
			c := Colors[i].rgb * (f * f * l.w)
			light += c
			glow += c * Colors[i].w
		}
	}

	rgb := scene.rgb*min(light, vec3(1)) + min(glow, vec3(1)) + vec3((hash(src)-0.5)*Amp)
	return vec4(rgb, scene.a)
}
`

func mustCompositeShader() *ebiten.Shader {
	s, err := ebiten.NewShader([]byte(compositeSrc))
	if err != nil {
		panic(err)
	}

	return s
}

// rootOf climbs to the tree root so a system node can scan the whole scene --
// the engine's "walk the tree, no registry" idiom (mirrors the examples' helper).
func rootOf(n Node) Node {
	for n.Parent() != nil {
		n = n.Parent()
	}

	return n
}
