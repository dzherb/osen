package engine

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

const eps = 1e-9

func TestCameraCentersOnPosition(t *testing.T) {
	t.Parallel()

	cam := NewCamera(640, 480) // Offset = {320, 240}
	cam.Position = Vector2{X: 100, Y: 50}

	// The point the camera is centered on lands exactly on Offset.
	got := cam.WorldToScreen(cam.Position)
	assert.InDelta(t, 320, got.X, eps)
	assert.InDelta(t, 240, got.Y, eps)
}

func TestCameraZoomScalesAboutCenter(t *testing.T) {
	t.Parallel()

	cam := NewCamera(640, 480)
	cam.Position = Vector2{X: 100, Y: 50}
	cam.Zoom = 2

	// 10 world units right of Position is drawn 20 screen px right of Offset.
	got := cam.WorldToScreen(Vector2{X: 110, Y: 50})
	assert.InDelta(t, 340, got.X, eps)
	assert.InDelta(t, 240, got.Y, eps)
}

func TestCameraRotation(t *testing.T) {
	t.Parallel()

	cam := NewCamera(640, 480)
	cam.Position = Vector2{X: 100, Y: 50}
	cam.Rotation = math.Pi / 2 // +x maps to +y

	got := cam.WorldToScreen(Vector2{X: 110, Y: 50})
	assert.InDelta(t, 320, got.X, eps)
	assert.InDelta(t, 250, got.Y, eps)
}

func TestCameraZeroZoomTreatedAsOne(t *testing.T) {
	t.Parallel()

	cam := &Camera{Offset: Vector2{X: 320, Y: 240}} // Zoom left at 0

	got := cam.WorldToScreen(Vector2{X: 10, Y: 0})
	assert.InDelta(t, 330, got.X, eps)
	assert.InDelta(t, 240, got.Y, eps)
}

func TestScreenToWorldRoundTrip(t *testing.T) {
	t.Parallel()

	cam := NewCamera(800, 600)
	cam.Position = Vector2{X: 42, Y: -17}
	cam.Zoom = 1.75
	cam.Rotation = 0.6

	for _, w := range []Vector2{{X: 0, Y: 0}, {X: 123, Y: 456}, {X: -50, Y: 200}} {
		back := cam.ScreenToWorld(cam.WorldToScreen(w))
		assert.InDelta(t, w.X, back.X, 1e-6)
		assert.InDelta(t, w.Y, back.Y, 1e-6)
	}
}

// TestViewSeedsTransformSweep is the integration point: seeding
// refreshTransforms with the camera's view (as Engine.Draw does) must place a
// node's globalCache exactly where WorldToScreen says it should draw.
func TestViewSeedsTransformSweep(t *testing.T) {
	t.Parallel()

	cam := NewCamera(640, 480)
	cam.Position = Vector2{X: 200, Y: 150}
	cam.Zoom = 1.5

	n := NewGroup()
	n.Transform().Position = Vector2{X: 260, Y: 150} // world position

	refreshTransforms(n, cam.View())

	want := cam.WorldToScreen(Vector2{X: 260, Y: 150})
	assert.InDelta(t, want.X, n.GlobalTransform().Position.X, 1e-6)
	assert.InDelta(t, want.Y, n.GlobalTransform().Position.Y, 1e-6)
}
