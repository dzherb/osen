package engine

import "github.com/hajimehoshi/ebiten/v2"

// Camera maps world space to screen space at draw time. The scene tree always
// lives in world coordinates -- game logic, collision, and picking are
// untouched -- and only rendering is translated/zoomed/rotated to follow the
// camera. (Picking is kept correct by converting the cursor back to world
// space with ScreenToWorld; see Engine.Update.)
//
// It is a plain field on Engine, like Network, not a node: assign
// engine.Camera and mutate Position/Zoom/Rotation from your own Update, e.g.
// to follow the player:
//
//	cam.Position = player.GlobalTransform().Position
//
// Leave Engine.Camera nil for no camera (world == screen) -- the zero-overhead
// default that skips the extra draw-time transform pass entirely.
//
// For a parent-scroll camera instead (no zoom/rotation, no multiple
// viewports) you don't need this at all: parent your world under a Group and
// move the Group's Transform -- the normal tree machinery scrolls everything.
type Camera struct {
	// Position is the world point the camera centers on (it maps to Offset).
	Position Vector2
	// Zoom scales the view: 1 is 1:1, 2 doubles apparent size. Defaults to 1
	// (NewCamera); a zero Zoom is treated as 1 so a bare &Camera{} still draws.
	Zoom float64
	// Rotation rotates the view clockwise, in radians.
	Rotation float64
	// Offset is the screen point Position maps to -- the screen center by
	// default (NewCamera), so the target sits in the middle of the window.
	// Set it elsewhere for an off-center viewport (e.g. split-screen).
	Offset Vector2
}

// NewCamera returns a camera centered on the middle of a screenWidth x
// screenHeight window, at 1:1 zoom and no rotation.
func NewCamera(screenWidth, screenHeight int) *Camera {
	return &Camera{
		Zoom:   1,
		Offset: Vector2{X: float64(screenWidth) / 2, Y: float64(screenHeight) / 2}, //nolint:mnd
	}
}

// View is the world->screen transform:
//
//	screen = Offset + R(Rotation) * Zoom * (world - Position)
//
// The engine seeds its draw-time transform sweep with it, so every node's
// GlobalTransform lands in screen space for the duration of Draw.
func (c *Camera) View() Transform {
	z := c.Zoom
	if z == 0 {
		z = 1
	}

	// rotScale carries the zoom+rotation with no translation, so applying it to
	// Position gives R*Zoom*Position -- the amount to subtract from Offset so
	// that View.Apply(Position) == Offset exactly.
	rotScale := Transform{Scale: Vector2{X: z, Y: z}, Rotation: c.Rotation}

	return Transform{
		Position: c.Offset.Sub(rotScale.Apply(c.Position)),
		Rotation: c.Rotation,
		Scale:    Vector2{X: z, Y: z},
	}
}

// WorldToScreen maps a world point to where it is drawn on screen.
func (c *Camera) WorldToScreen(world Vector2) Vector2 { return c.View().Apply(world) }

// ScreenToWorld maps a screen point (e.g. the cursor) back into world space.
// The engine uses it to keep picking correct under a camera; games use it to
// turn a click into a world position.
func (c *Camera) ScreenToWorld(screen Vector2) Vector2 { return c.View().Unapply(screen) }

// CursorWorld returns the current cursor position in world space. If cam is
// nil (no camera set) it returns raw screen coordinates unchanged. Use this
// anywhere you need the cursor as a world point -- drag, aim, placement.
func CursorWorld(cam *Camera) Vector2 {
	cx, cy := ebiten.CursorPosition()
	pos := Vector2{X: float64(cx), Y: float64(cy)}

	if cam == nil {
		return pos
	}

	return cam.ScreenToWorld(pos)
}
