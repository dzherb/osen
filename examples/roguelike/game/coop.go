package game

// Headless skips creating ebiten sprites/images during world construction, so
// the same node constructors can build the world on a headless co-op server
// (which has no graphics context). Set it true before building the server's
// scene. The view layer already no-ops on a nil sprite, so gameplay is
// unaffected. ponytail: a global is fine -- a process is either the server or a
// client, never both.
var Headless bool //nolint:gochecknoglobals

// Exported for the co-op net layer (package main), so it can match the engine's
// collision filtering and the shared movement speed without reaching into
// unexported internals.
const (
	LayerWall   = layerWall
	LayerPlayer = layerPlayer
	PlayerSpeed = playerSpeed
)

// Entity kind tags shared with the wire codec (package main). The server stamps
// these on each snapshot; the client maps them back to a constructor via the
// SpawnRegistry. Defined here because the entity (enemy.kind, etc.) is the
// source of truth -- the codec just mirrors them.
const (
	KindPlayer  = "player"
	KindChaser  = "chaser"
	KindDasher  = "dasher"
	KindShooter = "shooter"
	KindShot    = "shot"
)
