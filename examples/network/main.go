package main

import (
	"flag"
	"log"
)

const (
	defaultAddr = "localhost:7777"
	tickRate    = 20    // server simulation + broadcast Hz
	interpDelay = 0.075 // client renders this many seconds behind

	screenW = 640
	screenH = 480

	// Shared gameplay constants — the same numbers drive the server's
	// authoritative simulation and the client's local prediction, so they
	// must agree. This is why they live here rather than on either side.
	playerSpeed = 200.0 // pixels / second
	pushRadius  = 70.0  // a player within this distance shoves a crate
	pushForce   = 900.0 // shove acceleration at point-blank range
	crateDamp   = 0.86  // per-tick crate velocity damping

	// Collision layers: crates listen for players (to be shoved); players
	// listen for nothing (the server reads pushes from the crate side).
	layerPlayer uint32 = 1 << 0
	layerCrate  uint32 = 1 << 1

	msgTypeJoin    = "join"    // client→server: ask to join (until a welcome arrives)
	msgTypeWelcome = "welcome" // server→client: your node id + spawn position
	msgTypeSnap    = "snap"    // server→client: authoritative snapshot (any entity)
	msgTypeDespawn = "despawn" // server→client: an entity left
	msgTypeInput   = "input"   // client→server: movement intent this frame

	kindPlayer = "player"
	kindCrate  = "crate"
)

// Msg is the in-memory message used by the game code; the wire format is a
// compact binary encoding (see codec.go), because the transport is UDP. A stream
// codec like gob can't ride UDP -- it numbers values in order, so the first lost
// or reordered datagram desyncs it forever -- so each datagram is self-contained:
// a 1-byte type tag plus only that type's fields.
//
// A datagram is a frame (a batch of messages). Server→client batches a whole
// tick's snapshots into one frame, so it's one packet, not one per entity.
// Client→server is one message per datagram (a join, or one input per frame).
//
// t field discriminates:
//
//	welcome — server→client on connect: the id of your own player node
//	snap    — server→client: one entity's authoritative position + kind
//	despawn — server→client: an entity left
//	input   — client→server: movement intent this frame
//
// There is no explicit spawn message: a client spawns a node the first time it
// sees a snapshot for an unknown id, building the right type from Kind via the
// engine's SpawnRegistry. New object types need no protocol change.
//
// Prediction/reconciliation rides two extra fields: an input carries a Seq, and
// the snapshot for a player echoes the last Seq the server applied as Ack, so
// the client can drop acked inputs and replay the rest (see LocalPlayer).
type Msg struct {
	T      string  `json:"t"`
	ID     uint64  `json:"id,omitempty"`      // entity id (snap/despawn)
	YourID uint64  `json:"your_id,omitempty"` // welcome only
	Kind   string  `json:"k,omitempty"`       // snap: kindPlayer | kindCrate
	X      float64 `json:"x"`                 // no omitempty: 0 is a valid coord
	Y      float64 `json:"y"`
	DX     float64 `json:"dx"` // keyboard input: normalised direction [-1,1]
	DY     float64 `json:"dy"`
	Seq    uint64  `json:"seq,omitempty"` // input→server: this command's sequence number
	Ack    uint64  `json:"ack,omitempty"` // player snap→client: last input seq the server applied
	VX     float64 `json:"vx,omitempty"`  // crate snap→client: velocity, for client dead-reckoning
	VY     float64 `json:"vy,omitempty"`
	Ping   float64 `json:"ping,omitempty"` // input: my ping; player snap: that peer's ping
	Drag   bool    `json:"drag,omitempty"` // if true, TX/TY is the target position
	TX     float64 `json:"tx"`             // drag target x (no omitempty: 0 is valid)
	TY     float64 `json:"ty"`             // drag target y
}

func main() {
	mode := flag.String("mode", "client", "server|client")
	addr := flag.String("addr", defaultAddr, "host:port")

	flag.Parse()

	var err error

	switch *mode {
	case "server":
		err = runServer(*addr)
	case "client":
		err = runClient(*addr)
	default:
		log.Fatal("mode must be server or client")
	}

	if err != nil {
		log.Fatal(err)
	}
}
