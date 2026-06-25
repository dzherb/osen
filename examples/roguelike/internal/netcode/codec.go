// Package netcode is the roguelike's network layer: the wire codec, the
// client-side input predictor, the spawn registry, and the UDP server/client
// run loops. It imports the entity packages (player, enemy, world) to build the
// authoritative and client worlds; the entities themselves never import netcode.
package netcode

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Wire codec: a self-contained binary encoding for each UDP datagram. Every
// message carries everything to decode itself, so a lost/reordered datagram
// never desyncs the rest (the reason gob can't ride UDP). A message is a 1-byte
// tag + that type's fields; a frame is messages concatenated.
const (
	pktJoin    byte = iota + 1 // client->server: ask to join (no fields)
	pktWelcome                 // server->client: your id + spawn + floor seed
	pktSnap                    // server->client: one entity's state
	pktDespawn                 // server->client: an entity left
	pktInput                   // client->server: movement + attack intent
	pktLog                     // server->client: a game-log line
)

const (
	msgJoin    = "join"
	msgWelcome = "welcome"
	msgSnap    = "snap"
	msgDespawn = "despawn"
	msgInput   = "input"
	msgLog     = "log"
)

var errShortPacket = errors.New("net: truncated packet")

// Msg is the in-memory message; the wire form is the compact binary above. One
// uniform snap layout carries every entity kind -- a touch wasteful per packet,
// but it keeps the codec branch-free. ponytail: split per-kind snaps only if
// bandwidth ever matters.
type Msg struct {
	T      string
	ID     uint64  // entity id (snap/despawn)
	YourID uint64  // welcome: the id of your own player
	Kind   string  // snap: entity kind
	X, Y   float64 // position (snap/welcome)
	DX, DY float64 // input: movement intent
	Seq    uint64  // input: command sequence number
	Ack    uint64  // player snap: last input seq the server applied
	State  uint8   // snap: view state (enemy colour, player i-frames)
	HP     int     // player snap: current health (for the HUD)
	Attack bool    // input: attack pressed this frame
	Seed   int64   // welcome: floor-generation seed (shared layout)
	FX, FY float64 // player snap: facing (so a client's visual swing aims right)
	Atk    uint64  // player snap: swing counter (clients edge-detect to swing)

	Text    string // log: the line text
	LogKind uint8  // log: recipient scope / colour (core.LogKind)
	Name    string // player snap: display name (empty for non-player entities)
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
		b = appendF64(b, m.Y)

		return appendU64(b, uint64(m.Seed))
	case msgSnap:
		b = append(b, pktSnap)
		b = appendStr(b, m.Kind)
		b = appendU64(b, m.ID)
		b = appendF64(b, m.X)
		b = appendF64(b, m.Y)
		b = append(b, m.State)
		b = appendU16(b, clampHP(m.HP))
		b = appendU64(b, m.Ack)
		b = appendF64(b, m.FX)
		b = appendF64(b, m.FY)
		b = appendU64(b, m.Atk)

		return appendStr(b, m.Name)
	case msgDespawn:
		b = append(b, pktDespawn)

		return appendU64(b, m.ID)
	case msgInput:
		b = append(b, pktInput)
		b = appendU64(b, m.Seq)
		b = appendF64(b, m.DX)
		b = appendF64(b, m.DY)

		return append(b, boolByte(m.Attack))
	case msgLog:
		b = append(b, pktLog)
		b = appendStr(b, m.Text)

		return append(b, m.LogKind)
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
			m.Seed = int64(c.u64())
		case pktSnap:
			m = decodeSnap(&c)
		case pktDespawn:
			m.T = msgDespawn
			m.ID = c.u64()
		case pktInput:
			m.T = msgInput
			m.Seq = c.u64()
			m.DX, m.DY = c.f64(), c.f64()
			m.Attack = c.u8() != 0
		case pktLog:
			m.T = msgLog
			m.Text = c.str()
			m.LogKind = c.u8()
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

// decodeSnap reads the uniform snap body (everything after the tag). Split out so
// decodeFrame's switch stays small.
func decodeSnap(c *cursor) Msg {
	m := Msg{T: msgSnap}
	m.Kind = c.str()
	m.ID = c.u64()
	m.X, m.Y = c.f64(), c.f64()
	m.State = c.u8()
	m.HP = int(c.u16())
	m.Ack = c.u64()
	m.FX, m.FY = c.f64(), c.f64()
	m.Atk = c.u64()
	m.Name = c.str()

	return m
}

func clampHP(hp int) uint16 {
	switch {
	case hp < 0:
		return 0
	case hp > math.MaxUint16:
		return math.MaxUint16
	default:
		return uint16(hp)
	}
}

func boolByte(v bool) byte {
	if v {
		return 1
	}

	return 0
}

func appendU64(b []byte, v uint64) []byte  { return binary.LittleEndian.AppendUint64(b, v) }
func appendU16(b []byte, v uint16) []byte  { return binary.LittleEndian.AppendUint16(b, v) }
func appendF64(b []byte, v float64) []byte { return appendU64(b, math.Float64bits(v)) }

// appendStr writes a 1-byte-length-prefixed string. Kind tags are short ASCII,
// so a byte length is plenty; the codec never needs to know the kinds themselves.
func appendStr(b []byte, s string) []byte {
	return append(append(b, byte(len(s))), s...)
}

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

func (c *cursor) u16() uint16 {
	if c.err || c.i+2 > len(c.b) {
		c.err = true

		return 0
	}

	v := binary.LittleEndian.Uint16(c.b[c.i:])
	c.i += 2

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

// str reads a 1-byte-length-prefixed string, latching err on underrun.
func (c *cursor) str() string {
	n := int(c.u8())
	if c.err || c.i+n > len(c.b) {
		c.err = true

		return ""
	}

	s := string(c.b[c.i : c.i+n])
	c.i += n

	return s
}
