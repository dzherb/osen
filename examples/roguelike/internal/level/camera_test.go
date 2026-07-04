package level

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The whole point of the resolution-independent camera: an on-screen object
// keeps the same fraction of the screen height at every resolution and aspect
// ratio, at the same userZoom. Before, cam.Zoom==1 meant 1 unit == 1 pixel, so
// a taller window just showed more world and shrank everything.
func TestDeriveZoomResolutionIndependent(t *testing.T) {
	t.Parallel()

	const objH = 64.0 // a player-sized world object

	frac := func(w, h float64) float64 { return deriveZoom(w, h, 1) * objH / h }

	base := frac(640, 480)
	// Same 4:3 shape, 4x the pixels: identical framing.
	assert.InDelta(t, base, frac(1280, 960), 1e-9)
	// Widescreen (taller pixel count, wider aspect): vertical fraction unchanged.
	assert.InDelta(t, base, frac(1920, 1080), 1e-9)
}

// Zooming out is clamped so the view never scrolls past the room walls.
func TestDeriveZoomClampsToRoom(t *testing.T) {
	t.Parallel()

	fit := minZoom(640, 480)
	assert.Equal(t, fit, deriveZoom(640, 480, 0.01), "tiny userZoom is floored at room-fit")
	assert.Greater(t, deriveZoom(640, 480, 1), fit, "default framing is inside the walls")
}
