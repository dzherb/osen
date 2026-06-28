package world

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

	return r
}

func (r *CameraRig) Update(dt float64) {
	// zoomMin is derived from the current viewport (Offset == screen center, so
	// the resolution is Offset*2) -- not from constants -- so a resolution change
	// retunes the limit automatically. It's the zoom at which the view exactly
	// fits the room, so zooming out never shows past the walls.
	zoomMin := minZoom(r.cam.Offset.X*2, r.cam.Offset.Y*2)

	switch {
	case engine.IsActionPressed("zoom_in"):
		r.cam.Zoom = math.Min(r.cam.Zoom*(1+dt), zoomMax)
	case engine.IsActionPressed("zoom_out"):
		r.cam.Zoom = math.Max(r.cam.Zoom*(1-dt), zoomMin)
	}

	// Enforce the minimum every frame, so a resolution change (which can raise
	// zoomMin) can't leave the view peeking past the walls.
	if r.cam.Zoom < zoomMin {
		r.cam.Zoom = zoomMin
	}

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

	pos := r.player.Center() // frame the body, not the feet collision box

	r.cam.Position = engine.Vector2{
		X: core.ClampF(pos.X, origin.X+half.X, origin.X+RoomW-half.X),
		Y: core.ClampF(pos.Y, origin.Y+half.Y, origin.Y+RoomH-half.Y),
	}
}

// minZoom is the zoom at which a viewW x viewH viewport exactly fits the room,
// i.e. the most you can zoom out before the view would show past the walls.
func minZoom(viewW, viewH float64) float64 {
	return math.Max(viewW/float64(RoomW), viewH/float64(RoomH))
}
