package game

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Room (world) and viewport (window) dimensions. The room is larger than the
// window so the follow camera actually scrolls. ponytail: hardcoded single
// rectangular arena. Phase 3 replaces this with ASCII templates + a
// TileMapLayer.
const (
	RoomW = 1024
	RoomH = 768

	ViewW = 640
	ViewH = 480

	wallThick = 16

	zoomMax = 3.0 // closest zoom-in; zoom-out is clamped to "view fits the room"
)

// NewArena builds the phase-1 test room: a floor, four solid border walls, one
// player in the center, and a handful of chasers. Everything is a plain node
// under one Scene, the unit a level swap (and later a server tick) operates on.
func NewArena(cam *engine.Camera) engine.Node {
	cam.Zoom = 1 // reset any zoom carried over from before a restart

	scene := engine.NewScene()

	scene.AddChild(floor())

	for _, w := range borderWalls() {
		scene.AddChild(w)
	}

	player := NewPlayer()
	player.Transform().Position = engine.Vector2{X: RoomW / 2, Y: RoomH / 2}
	scene.AddChild(player)

	for _, p := range []engine.Vector2{
		{X: 120, Y: 120}, {X: RoomW - 120, Y: 120},
		{X: 120, Y: RoomH - 120}, {X: RoomW - 120, Y: RoomH - 120},
	} {
		e := NewEnemy()
		e.Transform().Position = p
		scene.AddChild(e)
	}

	scene.AddChild(NewCameraRig(cam, player))
	scene.AddChild(NewHUD(player))

	return scene
}

// CameraRig keeps the camera centered on the player, clamped so the view never
// scrolls past the room walls into empty space. A node (not engine logic) so
// the follow rule lives with the game and reads like everything else.
type CameraRig struct {
	engine.BaseNode

	cam    *engine.Camera
	player *Player
}

func NewCameraRig(cam *engine.Camera, player *Player) *CameraRig {
	r := engine.InitNode(&CameraRig{cam: cam, player: player})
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

	// Local (not Global) position: the player is a direct child of the scene
	// root, so local == world, and Transform is set the instant the player
	// spawns -- whereas globalCache only refreshes after UpdateTree, so reading
	// it would lag a frame and snap the camera to a corner right after a restart.
	pos := r.player.Transform().Position

	r.cam.Position = engine.Vector2{
		X: clampF(pos.X, half.X, RoomW-half.X),
		Y: clampF(pos.Y, half.Y, RoomH-half.Y),
	}
}

// minZoom is the zoom at which a viewW x viewH viewport exactly fits the room,
// i.e. the most you can zoom out before the view would show past the walls.
func minZoom(viewW, viewH float64) float64 {
	return math.Max(viewW/float64(RoomW), viewH/float64(RoomH))
}

// clampF clamps v to [lo, hi]; if the room is smaller than the view (lo > hi)
// it centers on the midpoint instead of jumping to a corner.
func clampF(v, lo, hi float64) float64 {
	if lo > hi {
		return (lo + hi) / 2
	}

	if v < lo {
		return lo
	}

	if v > hi {
		return hi
	}

	return v
}

// floor tiling. A subtle two-shade checkerboard gives the eye a fixed
// reference so the camera scroll doesn't feel like sliding on a blank void.
const floorTile = 64

var (
	floorDark  = color.RGBA{R: 28, G: 28, B: 36, A: 255}
	floorLight = color.RGBA{R: 38, G: 38, B: 50, A: 255}
)

// floor is a single full-room sprite (still one node, not a TileMapLayer) with a
// checkerboard painted into its image once at construction, drawn under
// everything (negative z).
func floor() *engine.Sprite {
	img := ebiten.NewImage(RoomW, RoomH)
	img.Fill(floorDark)

	cols := (RoomW + floorTile - 1) / floorTile
	rows := (RoomH + floorTile - 1) / floorTile

	for row := range rows {
		for col := range cols {
			if (col+row)%2 == 1 {
				fillRect(
					img,
					float64(col*floorTile), float64(row*floorTile),
					floorTile, floorTile, floorLight,
				)
			}
		}
	}

	s := engine.NewSprite(img)
	s.Transform().Position = engine.Vector2{X: RoomW / 2, Y: RoomH / 2}
	s.SetZIndex(-10)
	s.SetName("Floor")

	return s
}

// borderWalls returns the four static bodies framing the room.
func borderWalls() []*engine.Body {
	return []*engine.Body{
		wall(RoomW/2, wallThick/2, RoomW, wallThick),       // top
		wall(RoomW/2, RoomH-wallThick/2, RoomW, wallThick), // bottom
		wall(wallThick/2, RoomH/2, wallThick, RoomH),       // left
		wall(RoomW-wallThick/2, RoomH/2, wallThick, RoomH), // right
	}
}

func wall(x, y, w, h float64) *engine.Body {
	b := engine.NewStaticBody(engine.RectShape{HalfWidth: w / 2, HalfHeight: h / 2})
	b.Transform().Position = engine.Vector2{X: x, Y: y}
	b.SetLayer(layerWall)
	b.SetMask(0) // static; the moving body's mask drives push-out
	b.SetName("Wall")

	img := ebiten.NewImage(int(w), int(h))
	img.Fill(color.RGBA{R: 70, G: 70, B: 90, A: 255})
	b.AddChild(engine.NewSprite(img))

	return b
}
