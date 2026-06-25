package game

import (
	"math/rand"
	"time"

	"osen/engine"
)

const roomCount = 6 // rooms generated per floor

// enemyKinds are the constructors a room draws from when populating spawns.
var enemyKinds = []func() *Enemy{NewChaser, NewDasher, NewShooter}

// cell is a room's coordinate on the floor grid.
type cell struct{ gx, gy int }

// directions are the four room neighbours. For a door placed on a room's side,
// `door` is its local position on that wall and `entry` is where the player
// lands in the neighbour reached through it (inset well past the return door so
// it can't immediately re-trigger).
const (
	doorEdge  = wallThick + 24 // door trigger center, inset from the wall
	entryEdge = 120            // arrival point, inset further than the return door
)

var directions = []struct {
	dx, dy      int
	door, entry engine.Vector2
}{
	{
		dx:    0,
		dy:    -1,
		door:  engine.Vector2{X: RoomW / 2, Y: doorEdge},
		entry: engine.Vector2{X: RoomW / 2, Y: RoomH - entryEdge},
	}, // North
	{
		dx:    0,
		dy:    1,
		door:  engine.Vector2{X: RoomW / 2, Y: RoomH - doorEdge},
		entry: engine.Vector2{X: RoomW / 2, Y: entryEdge},
	}, // South
	{
		dx:    -1,
		dy:    0,
		door:  engine.Vector2{X: doorEdge, Y: RoomH / 2},
		entry: engine.Vector2{X: RoomW - entryEdge, Y: RoomH / 2},
	}, // West
	{
		dx:    1,
		dy:    0,
		door:  engine.Vector2{X: RoomW - doorEdge, Y: RoomH / 2},
		entry: engine.Vector2{X: entryEdge, Y: RoomH / 2},
	}, // East
}

// generateLayout lays out `n` connected rooms by a random walk from (0,0), so
// the result is always reachable. Revisited cells just don't grow the set.
func generateLayout(n int, rng *rand.Rand) map[cell]bool {
	cells := map[cell]bool{{}: true}
	cur := cell{}

	for len(cells) < n {
		d := directions[rng.Intn(len(directions))]
		cur = cell{cur.gx + d.dx, cur.gy + d.dy}
		cells[cur] = true
	}

	return cells
}

// NewFloor builds the whole floor as one scene: every room is in the tree at its
// own world offset (so the engine simulates them all -- the multiplayer model),
// doors link adjacent rooms, and the player starts in the (0,0) room.
func NewFloor(cam *engine.Camera) engine.Node {
	cam.Zoom = 1 // reset any zoom carried over from before a restart

	scene := engine.NewScene()

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	cells := generateLayout(roomCount, rng)

	rooms := make(map[cell]*Room, len(cells))

	for c := range cells {
		r := NewRoom(c)
		rooms[c] = r
		scene.AddChild(r)
	}

	// A door wherever a room has a neighbour in the layout.
	for c, r := range rooms {
		for _, d := range directions {
			if target, ok := rooms[cell{c.gx + d.dx, c.gy + d.dy}]; ok {
				r.AddChild(NewDoor(d.door, target, d.entry))
			}
		}
	}

	// Enemies live at scene level (world space), each tagged with its room, so
	// they z-order with the player. The start room stays empty.
	for c, r := range rooms {
		if c == (cell{}) {
			continue
		}

		for _, local := range enemySpawns() {
			e := enemyKinds[rng.Intn(len(enemyKinds))]()
			e.room = r
			e.Transform().Position = r.Transform().Position.Add(local)
			scene.AddChild(e)
		}
	}

	start := rooms[cell{}]

	player := NewPlayer()
	player.room = start
	player.Transform().Position = start.Transform().Position.Add(
		engine.Vector2{X: RoomW / 2, Y: RoomH / 2},
	)
	scene.AddChild(player)

	scene.AddChild(NewCameraRig(cam, player))
	scene.AddChild(NewHUD(player))
	scene.AddChild(NewMinimap(cells, player))

	return scene
}
