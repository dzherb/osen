package level

import (
	"embed"
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

//go:embed assets/campfire*.png
var campfireAssets embed.FS //nolint:gochecknoglobals

// Lighting for the forest run. The city stays in full daylight (no light layer);
// the forest is a dim place lit by the player's torch and the odd campfire, so a
// LightLayer with a dark-blue ambient goes above the world and below the HUD.

// forestAmbient is the forest's "darkness level": a cool near-dark blue. Unlit
// pixels collapse toward it; lights carve warm pockets out of it. Lift it toward
// grey for a brighter run, drop it toward black for a pitch-dark cave.
var forestAmbient = color.RGBA{R: 42, G: 48, B: 74, A: 255} //nolint:gochecknoglobals

// campfireColor is a warm orange; the flicker rides on its brightness.
var campfireColor = color.RGBA{R: 255, G: 150, B: 70, A: 255} //nolint:gochecknoglobals

// campfireFrames caches the decoded animation frames so each campfire
// instance doesn't re-decode the PNGs.
var campfireFrames []*ebiten.Image //nolint:gochecknoglobals

// newForestLighting is the compositor for a forest scene, z-ordered above the
// world and below the HUD (core.ZLighting).
func newForestLighting() *engine.LightLayer {
	l := engine.NewLightLayer(forestAmbient)
	l.SetZIndex(core.ZLighting)
	l.SetName("Lighting")

	return l
}

// Campfire is a static warm light that flickers, the headline "pretty light"
// prop: a Light whose Intensity wobbles so the glow breathes, over a
// campfire sprite. Drop it in a room and it lights the area; stand a
// torch-carrying player next to it and the two glows reinforce (additive)
// instead of stacking into a white blob.
type Campfire struct {
	engine.BaseNode

	light *engine.Light
	t     float64
}

// Flicker tuning: intensity oscillates around 1 at two beat frequencies so it
// never looks like a clean sine. campfireGlow blooms the core a touch (the
// additive pass) so the fire shines rather than only revealing the floor.
const (
	campfireRadius = 290.0 * core.Scale
	campfireGlow   = 0.1

	flickerBase    = 1.0
	flickerAmp     = 0.18
	flickerHz1     = 7.0
	flickerHz2     = 13.0
	secondHarmonic = 0.5 // weight of the second sine in the flicker sum
	flickerNorm    = 1.5 // normalises the two summed sines back to ~[-1,1]

	// The fire's ground point in SOURCE PIXELS (every frame is 117x208, see
	// engine.Sprite.Origin): centred across, and low -- down among the logs, not
	// in the middle of the flame -- so the fire stands on the floor and depth-sorts
	// against players by where its base is, not by where its tallest lick reaches.
	// A few px above the bottom edge tucks the logs into the ground.
	campfireOriginX = 117.0 / 2
	campfireOriginY = 190.0
)

// campfireOrigin is the base of the fire in frame pixels.
func campfireOrigin() engine.Vector2 {
	return engine.Vector2{X: campfireOriginX, Y: campfireOriginY}
}

// NewCampfire places a flickering campfire (sprite + light) at localPos
// within its parent.
func NewCampfire(localPos engine.Vector2) *Campfire {
	c := engine.InitNode(&Campfire{light: engine.NewLight(campfireColor, campfireRadius)})
	c.light.Glow = campfireGlow
	c.Transform().Position = localPos
	c.SetZIndex(core.DepthZ(localPos.Y)) // sort with entities so players pass in front/behind
	c.SetName("Campfire")

	c.AddChild(c.light)

	fire := core.AttachAnimatedSprite(
		c,
		func() []*ebiten.Image {
			if campfireFrames == nil {
				img1 := engine.MustLoadImage(campfireAssets, "assets/campfire1.png")
				img2 := engine.MustLoadImage(campfireAssets, "assets/campfire2.png")
				img3 := engine.MustLoadImage(campfireAssets, "assets/campfire3.png")
				img4 := engine.MustLoadImage(campfireAssets, "assets/campfire4.png")
				img5 := engine.MustLoadImage(campfireAssets, "assets/campfire5.png")
				campfireFrames = []*ebiten.Image{
					img1, img2, img3, img4, img5,
					img4, img3, img2,
				}
			}

			return campfireFrames
		},
		8,
	)
	// Every frame shares the one origin, so seating it once is enough.
	if fire != nil {
		core.SeatSprite(&fire.Sprite, campfireOrigin(), 0)
	}

	return c
}

func (c *Campfire) Update(dt float64) {
	c.t += dt
	// Two detuned sines summed: a lively, non-repeating flicker.
	wobble := math.Sin(c.t*flickerHz1) + secondHarmonic*math.Sin(c.t*flickerHz2)
	c.light.Intensity = flickerBase + flickerAmp*wobble/flickerNorm
}
