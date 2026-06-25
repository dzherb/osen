package game

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Room (world) and viewport (window) dimensions. The room is larger than the
// window so the follow camera actually scrolls. ponytail: rectangular rooms,
// fixed enemy spawns. Phase 3-proper replaces interiors with ASCII templates.
const (
	RoomW = 1024
	RoomH = 768

	ViewW = 640
	ViewH = 480

	wallThick = 16
	roomGap   = 256 // world-space gap between adjacent rooms (keeps them isolated)

	zoomMax = 3.0 // closest zoom-in; zoom-out is clamped to "view fits the room"
)

// Room is one cell of the floor: a static environment subtree (floor, walls,
// doors) positioned at a distinct world offset, so every room lives in the tree
// at once and the engine simulates them all -- the multiplayer model (players
// can be in different rooms; the server ticks the whole floor; rooms stay
// isolated purely by being far apart in world space). Entities (players,
// enemies) are NOT children here -- they sit at scene level in world space, so
// z-index orders them together (corpses behind living bodies).
type Room struct {
	engine.BaseNode

	Cell cell
}

func NewRoom(c cell) *Room {
	r := engine.InitNode(&Room{Cell: c})
	r.Transform().Position = roomWorldOrigin(c)
	r.SetZIndex(zRoom) // whole environment draws behind entities and corpses
	r.SetName("Room")

	if !Headless {
		r.AddChild(floor()) // visual only; walls below carry the collision
	}

	for _, w := range borderWalls() {
		r.AddChild(w)
	}

	return r
}

// roomWorldOrigin is the top-left world position of a grid cell.
func roomWorldOrigin(c cell) engine.Vector2 {
	return engine.Vector2{
		X: float64(c.gx) * (RoomW + roomGap),
		Y: float64(c.gy) * (RoomH + roomGap),
	}
}

func enemySpawns() []engine.Vector2 {
	return []engine.Vector2{
		{X: 200, Y: 200},
		{X: RoomW - 200, Y: 200},
		{X: RoomW / 2, Y: RoomH - 200},
	}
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

	// Clamp to the player's *current* room: each room sits at its own world
	// origin, so the camera frames whichever one the player is in and never
	// scrolls into the gap between rooms. Local (not Global) position avoids the
	// one-frame globalCache lag that would snap the camera on a restart/transition.
	var origin engine.Vector2
	if r.player.room != nil {
		origin = r.player.room.Transform().Position
	}

	pos := r.player.Transform().Position

	r.cam.Position = engine.Vector2{
		X: clampF(pos.X, origin.X+half.X, origin.X+RoomW-half.X),
		Y: clampF(pos.Y, origin.Y+half.Y, origin.Y+RoomH-half.Y),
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

// floor is a full-room sprite (one node, not a TileMapLayer) drawn under
// everything (negative z). Every room shares one cached checkerboard image.
func floor() *engine.Sprite {
	s := engine.NewSprite(floorImage())
	s.Transform().Position = engine.Vector2{X: RoomW / 2, Y: RoomH / 2}
	s.SetZIndex(-10)
	s.SetName("Floor")

	return s
}

var floorImg *ebiten.Image

func floorImage() *ebiten.Image {
	if floorImg != nil {
		return floorImg
	}

	floorImg = ebiten.NewImage(RoomW, RoomH)
	floorImg.Fill(floorDark)

	cols := (RoomW + floorTile - 1) / floorTile
	rows := (RoomH + floorTile - 1) / floorTile

	for row := range rows {
		for col := range cols {
			if (col+row)%2 == 1 {
				fillRect(
					floorImg,
					float64(col*floorTile), float64(row*floorTile),
					floorTile, floorTile, floorLight,
				)
			}
		}
	}

	return floorImg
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

	if !Headless {
		img := ebiten.NewImage(int(w), int(h))
		img.Fill(color.RGBA{R: 70, G: 70, B: 90, A: 255})
		b.AddChild(engine.NewSprite(img))
	}

	return b
}
