package level

import (
	"math"
	"math/rand"
	"time"

	"osen/engine"
	"osen/examples/roguelike/internal/enemy"
	"osen/examples/roguelike/internal/player"
)

const roomCount = 6 // rooms generated per floor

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

var directions = []struct { //nolint:gochecknoglobals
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

// buildRoomScene builds the room environment (every room in the tree at its own
// world offset, doors linking neighbours) deterministically from seed -- so the
// server and every client lay the floor out identically when they share a seed.
// doorsActive gates door transitions: on (server/single-player) doors move the
// player; off (client) the doors are inert decoration -- the server owns
// transitions and the snapshot repositions the player. Returns the layout cells
// and the rng (positioned just past layout) so the caller can spawn enemies.
func buildRoomScene(
	seed int64,
	doorsActive bool,
) (*engine.Scene, map[cell]*Room, map[cell]bool, *rand.Rand) {
	rng := rand.New(rand.NewSource(seed))
	cells := generateLayout(roomCount, rng)

	scene := engine.NewScene()
	rooms := make(map[cell]*Room, len(cells))

	for c := range cells {
		r := NewRoom(c)
		rooms[c] = r
		scene.AddChild(r)
	}

	for c, r := range rooms {
		for _, d := range directions {
			if target, ok := rooms[cell{c.gx + d.dx, c.gy + d.dy}]; ok {
				door := NewDoor(d.door, target, d.entry)
				door.active = doorsActive
				r.AddChild(door)
			}
		}
	}

	return scene, rooms, cells, rng
}

// spawnEnemies populates every room except the start with a random mix of kinds,
// at scene level (world space) so they z-order with the players. Server- and
// single-player-only; clients receive enemies over the network instead.
func spawnEnemies(scene *engine.Scene, rooms map[cell]*Room, rng *rand.Rand) {
	for c, r := range rooms {
		if c == (cell{}) {
			continue
		}

		for _, local := range enemySpawns() {
			e := enemy.New(enemy.Kinds[rng.Intn(len(enemy.Kinds))])
			e.SetRoom(r)
			e.Transform().Position = r.Transform().Position.Add(local)
			scene.AddChild(e)
		}
	}
}

// startSpawn is the world-space center of the start room -- where every player
// (single-player or joining a server) appears.
func startSpawn(rooms map[cell]*Room) engine.Vector2 {
	return rooms[cell{}].Transform().Position.Add(engine.Vector2{X: RoomW / 2, Y: RoomH / 2})
}

// NewFloor builds the whole single-player floor: rooms, doors, enemies, and the
// camera/HUD/minimap bound to the local player. The player is passed in (built
// and hero-adopted by the caller) so its persistent identity survives a restart;
// the game log is passed in for the same reason, and a DeathWatcher pushes the
// death line to it.
func NewFloor(cam *engine.Camera, gameLog *GameLog, p *player.Player) engine.Node {
	cam.Zoom = 1 // reset any zoom carried over from before a restart

	scene, rooms, cells, rng := buildRoomScene(time.Now().UnixNano(), true)
	spawnEnemies(scene, rooms, rng)

	p.SetRoom(rooms[cell{}])
	p.Transform().Position = startSpawn(rooms)
	scene.AddChild(p)

	scene.AddChild(NewCameraRig(cam, p))
	scene.AddChild(player.NewHUD(p))
	scene.AddChild(NewMinimap(cells, p))
	scene.AddChild(newDeathWatcher(p, gameLog))

	return scene
}

// BuildServerFloor builds the authoritative headless floor from seed: rooms,
// active doors, and enemies. Players are added on join. No camera/HUD/minimap --
// the server has no graphics. Call with core.Headless = true.
func BuildServerFloor(seed int64) *engine.Scene {
	scene, rooms, _, rng := buildRoomScene(seed, true)
	spawnEnemies(scene, rooms, rng)

	return scene
}

// BuildClientFloor builds the client's visual floor from the server's seed
// (rooms only, inert doors) and wires the camera rig, HUD, and minimap to the
// local player. A roomTracker keeps the local player's current room in sync from
// its world position, so the camera and minimap work without running door logic.
// The game log is not built here -- it lives in the Persistent bucket so it spans
// floors; the client owns it and pushes server log lines to it.
func BuildClientFloor(seed int64, cam *engine.Camera, local *player.Player) *engine.Scene {
	cam.Zoom = 1

	scene, rooms, cells, _ := buildRoomScene(seed, false)

	local.SetRoom(rooms[cell{}])
	local.Transform().Position = startSpawn(rooms)
	scene.AddChild(local)

	scene.AddChild(NewCameraRig(cam, local))
	scene.AddChild(player.NewHUD(local))
	scene.AddChild(NewMinimap(cells, local))
	scene.AddChild(newRoomTracker(rooms, local))

	return scene
}

// roomTracker assigns the local player's current room from its world position
// each frame. The server moves players between rooms (snapshots reposition
// them); the client never runs door logic, so it derives "which room am I in?"
// geometrically instead -- enough for the camera clamp and minimap highlight.
type roomTracker struct {
	engine.BaseNode

	rooms  map[cell]*Room
	player *player.Player
}

func newRoomTracker(rooms map[cell]*Room, p *player.Player) *roomTracker {
	t := engine.InitNode(&roomTracker{rooms: rooms, player: p})
	t.SetName("RoomTracker")

	return t
}

func (t *roomTracker) Update(float64) {
	if r, ok := t.rooms[cellAtWorld(t.player.Transform().Position)]; ok {
		t.player.SetRoom(r)
	}
}

// cellAtWorld is the inverse of roomWorldOrigin: which room cell contains a
// world position. Rooms tile on a RoomW+roomGap / RoomH+roomGap grid but only
// fill the RoomW x RoomH part of each cell, so the player is always inside a
// room (never in the gap). Floor (not Round) maps the whole room to its cell --
// Round would flip to the next cell at the room's midpoint, jumping the camera a
// room early.
func cellAtWorld(pos engine.Vector2) cell {
	return cell{
		gx: int(math.Floor(pos.X / (RoomW + roomGap))),
		gy: int(math.Floor(pos.Y / (RoomH + roomGap))),
	}
}
