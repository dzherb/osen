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
	KindRat     = "rat"
	KindShot    = "shot"
	KindBlood   = "blood"
	KindHeart   = "heart"
	KindCoin    = "coin"
	KindRock    = "rock"
)

// OneShot marks a Synchronizable as fire-and-forget: the server replicates its
// birth once and then never re-syncs or despawns it, because each machine runs
// the same short deterministic life (a blood burst fading out). It's purely a
// bandwidth optimization layered on the normal replication -- it does NOT affect
// where the node ends up in the tree (that's the snapshot's parent id, like any
// node), so removing it just makes the visual re-sync every tick.
type OneShot interface{ OneShot() }
