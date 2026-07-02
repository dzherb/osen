package engine

import (
	"image/color"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLightFalloff(t *testing.T) {
	t.Parallel()

	// Bright at the centre, dark at and past the edge.
	assert.Equal(t, 1.0, lightFalloff(0), "centre is full brightness")
	assert.Equal(t, 0.0, lightFalloff(1), "edge is dark")
	assert.Equal(t, 0.0, lightFalloff(4), "past the edge stays dark, never negative")

	// Strictly decreasing across the disc, and always within [0,1].
	prev := lightFalloff(0)
	for d2 := 0.1; d2 < 1.0; d2 += 0.1 {
		f := lightFalloff(d2)
		assert.GreaterOrEqual(t, f, 0.0)
		assert.LessOrEqual(t, f, 1.0)
		assert.Less(t, f, prev, "falloff decreases toward the edge")
		prev = f
	}
}

func TestLightInView(t *testing.T) {
	t.Parallel()

	const w, h = 640.0, 480.0

	assert.True(t, lightInView(Vector2{X: 320, Y: 240}, 10, w, h), "inside the screen")
	assert.True(t, lightInView(Vector2{X: -50, Y: 240}, 60, w, h), "off-screen but reaching in")
	assert.True(t, lightInView(Vector2{X: w + 100, Y: h + 100}, 150, w, h), "corner overlap")
	assert.False(t, lightInView(Vector2{X: -200, Y: 240}, 100, w, h), "fully left of the screen")
	assert.False(t, lightInView(Vector2{X: w + 100, Y: h + 100}, 100, w, h), "misses the corner")
}

// newTestLightLayer builds a LightLayer without the shader (headless test: the
// GPU pass isn't exercised, only the CPU gather).
func newTestLightLayer() *LightLayer {
	return InitNode(&LightLayer{
		lights: make([]float32, maxShaderLights*vec4Size),
		colors: make([]float32, maxShaderLights*vec4Size),
	})
}

func TestCollectLights(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	layer := newTestLightLayer()
	root.AddChild(layer)

	on := NewLight(color.RGBA{R: 255, G: 150, B: 70, A: 255}, 100)
	on.Glow = 0.5
	on.Transform().Position = Vector2{X: 100, Y: 50}
	root.AddChild(on)

	off := NewLight(color.White, 100)
	off.Enabled = false
	root.AddChild(off)

	away := NewLight(color.White, 100) // 100px circle at x=-500: off-screen
	away.Transform().Position = Vector2{X: -500, Y: 50}
	root.AddChild(away)

	hot := NewLight(color.White, 100) // intensity beyond the cap gets clamped
	hot.Intensity = 100
	root.AddChild(hot)

	refreshTransforms(root, NewTransform())

	n := layer.collectLights(640, 480)
	require.Equal(t, 2, n, "disabled and off-screen lights are skipped")

	// First slot is the orange glow light: position/radius/intensity then rgb+glow.
	assert.Equal(t, []float32{100, 50, 100, 1}, layer.lights[:4])
	assert.InDelta(t, 1.0, layer.colors[0], 1e-3)
	assert.InDelta(t, 150.0/255, layer.colors[1], 1e-3)
	assert.InDelta(t, 70.0/255, layer.colors[2], 1e-3)
	assert.InDelta(t, 0.5, layer.colors[3], 1e-3)

	// Second slot is the over-hot light, intensity clamped to the cap.
	assert.Equal(t, float32(maxLightScale), layer.lights[7])
}

func TestCollectLightsScaleCarriesZoom(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	layer := newTestLightLayer()
	root.AddChild(layer)

	lt := NewLight(color.White, 100)
	root.AddChild(lt)

	// A camera zoom shows up as the seed transform's scale during draw.
	seed := NewTransform()
	seed.Scale = Vector2{X: 2, Y: 2}
	refreshTransforms(root, seed)

	n := layer.collectLights(640, 480)
	require.Equal(t, 1, n)
	assert.Equal(t, float32(200), layer.lights[2], "radius scales with zoom")
}
