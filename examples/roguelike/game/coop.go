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

// NewStartRoom builds the (0,0) room -- the shared arena for co-op stage 1
// (room transitions and other rooms come in a later stage).
func NewStartRoom() *Room { return NewRoom(cell{}) }
