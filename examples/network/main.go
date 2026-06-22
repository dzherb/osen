package main

import (
	"flag"
	"log"
)

const (
	defaultAddr  = "localhost:7777"
	tickRate     = 20      // server broadcast Hz
	interpDelay  = 0.075   // client renders this many seconds behind
	msgTypeInput = "input" // client→server: movement intent this frame
)

// Msg is the flat wire format for all messages (server ↔ client).
// One JSON object per line (json.Encoder writes \n; bufio.Scanner splits on \n).
//
// t field discriminates:
//
//	welcome — server→client on connect: your id + existing players
//	spawn   — server→client: a new player joined
//	despawn — server→client: a player left
//	snap    — server→client: authoritative position snapshot
//	input   — client→server: movement intent this frame
type Msg struct {
	T      string      `json:"t"`
	ID     uint64      `json:"id,omitempty"`      // player id (spawn/despawn/snap)
	YourID uint64      `json:"your_id,omitempty"` // welcome only
	X      float64     `json:"x"`                 // no omitempty: 0 is a valid coord
	Y      float64     `json:"y"`
	DX     float64     `json:"dx"` // keyboard input: normalised direction [-1,1]
	DY     float64     `json:"dy"`
	Drag   bool        `json:"drag,omitempty"`   // if true, TX/TY is the target position
	TX     float64     `json:"tx"`               // drag target x (no omitempty: 0 is valid)
	TY     float64     `json:"ty"`               // drag target y
	Others []OtherInfo `json:"others,omitempty"` // welcome: existing players
}

// OtherInfo is a compact snapshot of an already-connected player
// sent inside the welcome message.
type OtherInfo struct {
	ID uint64  `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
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
