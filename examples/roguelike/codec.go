package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Wire codec: a self-contained binary encoding for each UDP datagram. Adapted
// from examples/network -- every message carries everything to decode itself, so
// a lost/reordered datagram never desyncs the rest (the reason gob can't ride
// UDP). A message is a 1-byte tag + that type's fields; a frame is messages
// concatenated. Stage 1 is players only, so there's one entity kind.
const (
	pktJoin    byte = iota + 1 // client->server: ask to join (no fields)
	pktWelcome                 // server->client: your id + spawn position
	pktSnap                    // server->client: one entity's state
	pktDespawn                 // server->client: an entity left
	pktInput                   // client->server: movement intent
)

const (
	msgJoin    = "join"
	msgWelcome = "welcome"
	msgSnap    = "snap"
	msgDespawn = "despawn"
	msgInput   = "input"

	kindPlayer = "player"
)

var errShortPacket = errors.New("net: truncated packet")

// Msg is the in-memory message; the wire form is the compact binary above.
type Msg struct {
	T      string
	ID     uint64  // entity id (snap/despawn)
	YourID uint64  // welcome: the id of your own player
	Kind   string  // snap: entity kind
	X, Y   float64 // position (snap/welcome)
	DX, DY float64 // input: movement intent
	Seq    uint64  // input: command sequence number
	Ack    uint64  // player snap: last input seq the server applied
}

func encodeFrame(msgs []Msg) []byte {
	var b []byte
	for _, m := range msgs {
		b = appendMsg(b, m)
	}

	return b
}

func appendMsg(b []byte, m Msg) []byte {
	switch m.T {
	case msgJoin:
		return append(b, pktJoin)
	case msgWelcome:
		b = append(b, pktWelcome)
		b = appendU64(b, m.YourID)
		b = appendF64(b, m.X)

		return appendF64(b, m.Y)
	case msgSnap:
		b = append(b, pktSnap)
		b = appendU64(b, m.ID)
		b = appendF64(b, m.X)
		b = appendF64(b, m.Y)

		return appendU64(b, m.Ack)
	case msgDespawn:
		b = append(b, pktDespawn)

		return appendU64(b, m.ID)
	case msgInput:
		b = append(b, pktInput)
		b = appendU64(b, m.Seq)
		b = appendF64(b, m.DX)

		return appendF64(b, m.DY)
	default:
		return b
	}
}

func decodeFrame(data []byte) ([]Msg, error) {
	c := cursor{b: data}

	var msgs []Msg

	for c.more() {
		var m Msg

		switch tag := c.u8(); tag {
		case pktJoin:
			m.T = msgJoin
		case pktWelcome:
			m.T = msgWelcome
			m.YourID = c.u64()
			m.X, m.Y = c.f64(), c.f64()
		case pktSnap:
			m.T = msgSnap
			m.Kind = kindPlayer
			m.ID = c.u64()
			m.X, m.Y = c.f64(), c.f64()
			m.Ack = c.u64()
		case pktDespawn:
			m.T = msgDespawn
			m.ID = c.u64()
		case pktInput:
			m.T = msgInput
			m.Seq = c.u64()
			m.DX, m.DY = c.f64(), c.f64()
		default:
			return nil, fmt.Errorf("net: unknown packet tag %d", tag)
		}

		if c.err {
			return nil, errShortPacket
		}

		msgs = append(msgs, m)
	}

	return msgs, nil
}

func appendU64(b []byte, v uint64) []byte  { return binary.LittleEndian.AppendUint64(b, v) }
func appendF64(b []byte, v float64) []byte { return appendU64(b, math.Float64bits(v)) }

// cursor reads fixed-size fields, latching err on underrun so a truncated or
// garbage datagram fails cleanly instead of panicking.
type cursor struct {
	b   []byte
	i   int
	err bool
}

func (c *cursor) more() bool { return !c.err && c.i < len(c.b) }

func (c *cursor) u8() byte {
	if c.err || c.i+1 > len(c.b) {
		c.err = true

		return 0
	}

	v := c.b[c.i]
	c.i++

	return v
}

func (c *cursor) u64() uint64 {
	if c.err || c.i+8 > len(c.b) {
		c.err = true

		return 0
	}

	v := binary.LittleEndian.Uint64(c.b[c.i:])
	c.i += 8

	return v
}

func (c *cursor) f64() float64 { return math.Float64frombits(c.u64()) }
