// Package world builds the floor the entities live in: rooms, doors, the
// camera rig, and the minimap, plus the floor generator and the scene builders
// for single-player, server, and client. It imports core, player, and enemy;
// nothing imports world (it sits at the top of the entity stack).
package level

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// Room (world) and viewport (window) dimensions. The room is larger than the
// window so the follow camera actually scrolls. ponytail: rectangular rooms,
// fixed enemy spawns. ASCII-template interiors are a later phase.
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
	r.SetZIndex(core.ZRoom) // whole environment draws behind entities and corpses
	r.SetName("Room")

	if !core.Headless {
		r.AddChild(floor()) // visual only; walls below carry the collision

		for _, pos := range puddleSpots() {
			pd := NewPuddle()
			pd.Transform().Position = pos
			r.AddChild(pd)
		}
	}

	for _, w := range borderWalls() {
		r.AddChild(w)
	}

	return r
}

// newCityRoom builds the city hub: a single room at the origin with the warm
// city floor and the usual walls, but no puddles or neighbour doors -- the only
// way out is the forest gate the caller adds.
func newCityRoom() *Room {
	r := engine.InitNode(&Room{Cell: cell{}})
	r.Transform().Position = roomWorldOrigin(cell{})
	r.SetZIndex(core.ZRoom)
	r.SetName("CityRoom")

	if !core.Headless {
		s := engine.NewSprite(cityFloorImage())
		s.Transform().Position = engine.Vector2{X: RoomW / 2, Y: RoomH / 2}
		s.SetZIndex(-10)
		s.SetName("CityFloor")
		r.AddChild(s)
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

// puddleSpots are a couple of reflective puddles per room, for testing the
// effect. ponytail: fixed positions; real per-room decoration is a later phase.
func puddleSpots() []engine.Vector2 {
	return []engine.Vector2{
		{X: RoomW / 2, Y: RoomH/2 + 60},
		{X: RoomW/2 - 280, Y: RoomH/2 - 140},
	}
}

func enemySpawns() []engine.Vector2 {
	return []engine.Vector2{
		{X: 200, Y: 200},
		{X: RoomW - 200, Y: 200},
		{X: RoomW / 2, Y: RoomH - 200},
	}
}

// floor tiling. A subtle two-shade checkerboard gives the eye a fixed reference
// so the camera scroll doesn't feel like sliding on a blank void.
const floorTile = 64

var (
	floorDark  = color.RGBA{R: 28, G: 28, B: 36, A: 255} //nolint:gochecknoglobals
	floorLight = color.RGBA{R: 38, G: 38, B: 50, A: 255} //nolint:gochecknoglobals

	// The city floor is a warmer tone so the hub reads as a different place.
	cityFloorDark  = color.RGBA{R: 44, G: 36, B: 28, A: 255} //nolint:gochecknoglobals
	cityFloorLight = color.RGBA{R: 58, G: 48, B: 36, A: 255} //nolint:gochecknoglobals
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

var (
	floorImg     *ebiten.Image //nolint:gochecknoglobals
	cityFloorImg *ebiten.Image //nolint:gochecknoglobals
)

func floorImage() *ebiten.Image {
	if floorImg == nil {
		floorImg = checkerImage(floorDark, floorLight)
	}

	return floorImg
}

func cityFloorImage() *ebiten.Image {
	if cityFloorImg == nil {
		cityFloorImg = checkerImage(cityFloorDark, cityFloorLight)
	}

	return cityFloorImg
}

// checkerImage builds a full-room two-shade checkerboard.
func checkerImage(dark, light color.RGBA) *ebiten.Image {
	img := ebiten.NewImage(RoomW, RoomH)
	img.Fill(dark)

	cols := (RoomW + floorTile - 1) / floorTile
	rows := (RoomH + floorTile - 1) / floorTile

	for row := range rows {
		for col := range cols {
			if (col+row)%2 == 1 {
				core.FillRect(
					img,
					float64(col*floorTile), float64(row*floorTile),
					floorTile, floorTile, light,
				)
			}
		}
	}

	return img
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
	b.SetLayer(core.LayerWall)
	b.SetMask(0) // static; the moving body's mask drives push-out
	b.SetName("Wall")

	core.AttachSprite(b, func() *ebiten.Image {
		img := ebiten.NewImage(int(w), int(h))
		img.Fill(color.RGBA{R: 70, G: 70, B: 90, A: 255})

		return img
	})

	return b
}
