// Package world builds the floor the entities live in: rooms, doors, the
// camera rig, and the minimap, plus the floor generator and the scene builders
// for single-player, server, and client. It imports core, player, and enemy;
// nothing imports world (it sits at the top of the entity stack).
package level

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// Room (world) and viewport (window) dimensions. The room is larger than the
// window so the follow camera actually scrolls. ponytail: rectangular rooms,
// fixed enemy spawns. ASCII-template interiors are a later phase.
const (
	RoomW = 1024 * core.Scale
	RoomH = 768 * core.Scale

	ViewW = 640 // startup window size in PIXELS (not world units) -- unscaled
	ViewH = 480

	// viewSpanY is how many world units tall the camera shows at the default zoom
	// (userZoom 1), independent of the pixel resolution. It sets the on-screen
	// size of everything: the player (310 units tall) fills ~13% of the screen
	// height whether the window is 480px or 1080px tall. This is THE knob for the
	// default "distance" of the camera from the world -- see deriveZoom.
	viewSpanY = 480.0 * core.Scale

	wallThick = 16 * core.Scale
	wallDepth = 160 * core.Scale // collider extends this far *outward* past the visible wall so a
	// hard knockback can't tunnel through the thin (16px) visible slab in one
	// physics step: the body would have to cross wallDepth/2 of solid in a frame,
	// far more than any capped knockback travels. Visual stays wallThick.
	roomGap = 256 * core.Scale // world-space gap between adjacent rooms (keeps them isolated)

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

	return r
}

// addBorderWalls builds a room's four border walls in world space and adds them
// to the SCENE (not the room) at core.ZWall. A room subtree draws atomically at
// core.ZRoom -- below the ground-shadow layer -- so walls left inside it would
// let a shadow paint over them; lifted to the scene above ZShadow they occlude
// the shadow at their base instead. Collision is unaffected (the world walks the
// whole tree). Runs on the server too: the bodies carry collision, sprites are
// nil headless.
func addBorderWalls(scene *engine.Scene, r *Room) {
	for _, w := range borderWalls() {
		w.Transform().Position = w.Transform().Position.Add(r.Transform().Position)
		w.SetZIndex(core.ZWall)
		scene.AddChild(w)
	}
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
		s.Transform().Scale = engine.Vector2{
			X: core.Scale,
			Y: core.Scale,
		} // logical image -> native room
		s.SetZIndex(-10)
		s.SetName("CityFloor")
		r.AddChild(s)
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

// InVoid reports whether a world position lies outside every room cell: rooms
// tile a grid of RoomW x RoomH cells separated by roomGap, so a position whose
// cell-local coordinates fall in the gap is in the void between rooms. Nothing
// should ever live there -- the server watchdog and the knockback regression
// test use this to catch bodies escaping through walls.
func InVoid(pos engine.Vector2) bool {
	rx := math.Mod(pos.X, RoomW+roomGap)
	if rx < 0 {
		rx += RoomW + roomGap
	}

	ry := math.Mod(pos.Y, RoomH+roomGap)
	if ry < 0 {
		ry += RoomH + roomGap
	}

	return rx > RoomW || ry > RoomH
}

// puddleSpots are a couple of reflective puddles per room, for testing the
// effect. ponytail: fixed positions; real per-room decoration is a later phase.
func puddleSpots() []engine.Vector2 {
	return []engine.Vector2{
		{X: RoomW / 2, Y: RoomH/2 + 60*core.Scale},
		{X: RoomW/2 - 280*core.Scale, Y: RoomH/2 - 140*core.Scale},
	}
}

func enemySpawns() []engine.Vector2 {
	return []engine.Vector2{
		{X: 200 * core.Scale, Y: 200 * core.Scale},
		{X: RoomW - 200*core.Scale, Y: 200 * core.Scale},
		{X: RoomW / 2, Y: RoomH - 200*core.Scale},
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
	s.Transform().Scale = engine.Vector2{
		X: core.Scale,
		Y: core.Scale,
	} // logical image -> native room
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

// checkerImage builds a full-room two-shade checkerboard. It renders at the
// room's LOGICAL resolution (RoomW/Scale) and is stretched to the native room
// size by the floor sprite's Scale -- a flat checker upscales cleanly, so a
// native-sized room needs a modest texture instead of a Scale^2-bigger one.
func checkerImage(dark, light color.RGBA) *ebiten.Image {
	w := int(math.Round(RoomW / core.Scale))
	h := int(math.Round(RoomH / core.Scale))
	img := ebiten.NewImage(w, h)
	img.Fill(dark)

	cols := (w + floorTile - 1) / floorTile
	rows := (h + floorTile - 1) / floorTile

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

// borderWalls returns the four static bodies framing the room. Each `out` is the
// unit normal pointing out of the room, along which the collider is thickened.
func borderWalls() []*engine.Body {
	return []*engine.Body{
		wall(RoomW/2, wallThick/2, RoomW, wallThick, engine.Vector2{Y: -1}),      // top
		wall(RoomW/2, RoomH-wallThick/2, RoomW, wallThick, engine.Vector2{Y: 1}), // bottom
		wall(wallThick/2, RoomH/2, wallThick, RoomH, engine.Vector2{X: -1}),      // left
		wall(RoomW-wallThick/2, RoomH/2, wallThick, RoomH, engine.Vector2{X: 1}), // right
	}
}

// wall builds one border body. The collider is grown by wallDepth along `out`
// (the outward normal) with its inner face kept where the visible slab is; the
// body sits at the thickened collider's centre and the sprite is offset back so
// only the original wallThick slab is drawn.
func wall(x, y, w, h float64, out engine.Vector2) *engine.Body {
	cw := w + math.Abs(out.X)*wallDepth
	ch := h + math.Abs(out.Y)*wallDepth
	shift := out.Scale(wallDepth / 2) // collider centre moves outward by half the growth

	b := engine.NewStaticBody(engine.RectShape{HalfWidth: cw / 2, HalfHeight: ch / 2})
	b.Transform().Position = engine.Vector2{X: x + shift.X, Y: y + shift.Y}
	b.SetLayer(core.LayerWall)
	b.SetMask(0) // static; the moving body's mask drives push-out
	b.SetName("Wall")

	spr := core.AttachSprite(b, func() *ebiten.Image {
		// Render at logical size and upscale via the sprite Scale (like the floor),
		// so a native-sized wall slab isn't a Scale-times-bigger solid-color texture.
		img := ebiten.NewImage(int(math.Round(w/core.Scale)), int(math.Round(h/core.Scale)))
		img.Fill(color.RGBA{R: 70, G: 70, B: 90, A: 255})

		return img
	})
	if spr != nil { // nil on a headless server (no graphics)
		spr.Transform().Position = shift.Scale(-1) // draw the thin slab at the inner face
		spr.Transform().Scale = engine.Vector2{X: core.Scale, Y: core.Scale}
	}

	return b
}
