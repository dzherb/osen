package level

import (
	"math"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// CameraRig keeps the camera centered on the player, clamped so the view never
// scrolls past the room walls into empty space. A node (not engine logic) so the
// follow rule lives with the game and reads like everything else.
type CameraRig struct {
	engine.BaseNode

	cam    *engine.Camera
	player *player.Player
}

func NewCameraRig(cam *engine.Camera, p *player.Player) *CameraRig {
	r := engine.InitNode(&CameraRig{cam: cam, player: p})
	r.SetName("CameraRig")

	// UpdateTree walks children in z order, so a high z makes the rig update AFTER
	// the player (which sits at its DepthZ). That way the velocity step the rig adds
	// below is *this* frame's intent, not last frame's -- otherwise on the stop frame
	// it would still add the old full-speed step and overshoot, snapping back next
	// frame. ZOverlay clears any entity's DepthZ.
	r.SetZIndex(core.ZOverlay)

	return r
}

func (r *CameraRig) Update(dt float64) {
	screenW, screenH := r.cam.Offset.X*2, r.cam.Offset.Y*2

	// zoomMin is the pixels-per-unit at which the view exactly fits the room, so
	// zooming out never shows past the walls. base is the pixels-per-unit for the
	// default framing (viewSpanY world units tall) at this resolution -- see
	// deriveZoom for why zoom no longer depends on the pixel resolution.
	base := screenH / viewSpanY
	zoomMin := minZoom(screenW, screenH)

	switch {
	case core.IsInputCaptured(): // chat open: don't let Q/E typed into a message zoom
	case engine.IsActionPressed("zoom_in"):
		userZoom = math.Min(userZoom*(1+dt), zoomMax)
	case engine.IsActionPressed("zoom_out"):
		userZoom = math.Max(userZoom*(1-dt), zoomMin/base)
	}

	r.cam.Zoom = deriveZoom(screenW, screenH, userZoom)

	// Half the visible area in world units (Offset is the screen center).
	half := r.cam.Offset.Scale(1 / r.cam.Zoom)

	// Clamp to the player's *current* room: each room sits at its own world
	// origin, so the camera frames whichever one the player is in and never
	// scrolls into the gap between rooms. Local (not Global) position avoids the
	// one-frame globalCache lag that would snap the camera on a restart/transition.
	var origin engine.Vector2
	if room := r.player.Room(); room != nil {
		origin = room.Transform().Position
	}

	// Frame the body, not the feet box. The player is a physics body: SP
	// integrates its position AFTER this update pass, so Center() is still last
	// frame's spot -- add this frame's velocity step so the camera frames where the
	// body will actually draw. Without it the body rides a velocity-step ahead of
	// centre while moving and snaps back the moment you stop. (On the co-op client
	// Velocity stays zero and the position is already current, so this is a no-op.)
	pos := r.player.Center().Add(r.player.Velocity.Scale(dt))

	r.cam.Position = engine.Vector2{
		X: core.ClampF(pos.X, origin.X+half.X, origin.X+RoomW-half.X),
		Y: core.ClampF(pos.Y, origin.Y+half.Y, origin.Y+RoomH-half.Y),
	}
}

// userZoom is the player's Q/E zoom factor on top of the resolution-independent
// default framing: 1 is the default, >1 zooms in. Process-wide (like
// resolutionIndex) so it survives a session/scene rebuild. cam.Zoom itself is
// always derived from this via deriveZoom -- never set directly.
var userZoom = 1.0 //nolint:gochecknoglobals

// deriveZoom is the resolution-independent zoom rule. base = screenH / viewSpanY
// is the pixels-per-unit that shows viewSpanY world units tall REGARDLESS of the
// pixel resolution: a taller window renders the same slice of world at more
// pixels (sharper), not a wider view of it. So the player keeps the same
// fraction of the screen at every resolution; only the aspect ratio (extra
// width on a widescreen window) changes. The floor clamps zoom-out so the view
// never scrolls past the room walls.
func deriveZoom(screenW, screenH, userZoom float64) float64 {
	base := screenH / viewSpanY

	return math.Max(base*userZoom, minZoom(screenW, screenH))
}

// minZoom is the zoom at which a screenW x screenH viewport exactly fits the
// room, i.e. the most you can zoom out before the view would show past the walls.
func minZoom(screenW, screenH float64) float64 {
	return math.Max(screenW/float64(RoomW), screenH/float64(RoomH))
}
