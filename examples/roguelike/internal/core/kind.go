package core

// Headless skips creating ebiten sprites/images during world construction, so
// the same node constructors can build the world on a headless co-op server
// (which has no graphics context). Set it true before building the server's
// scene. The view layer already no-ops on a nil sprite, so gameplay is
// unaffected. ponytail: a global is fine -- a process is either the server or a
// client, never both.
var Headless bool //nolint:gochecknoglobals

// Entity kind tags shared with the wire codec (package netcode). The server
// stamps these on each snapshot; the client maps them back to a constructor via
// the SpawnRegistry. Defined here (not in the codec) because the entity is the
// source of truth -- the codec just mirrors them as opaque strings.
const (
	KindPlayer  = "player"
	KindChaser  = "chaser"
	KindDasher  = "dasher"
	KindShooter = "shooter"
	KindShot    = "shot"
)
