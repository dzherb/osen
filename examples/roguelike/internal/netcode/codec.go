// Package netcode is the roguelike's network layer: the wire codec, the
// client-side input predictor, the spawn registry, and the UDP server/client
// run loops. It imports the entity packages (player, enemy, world) to build the
// authoritative and client worlds; the entities themselves never import netcode.
package netcode

import (
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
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
	pktSetName                 // client->server: choose this hero's name
	pktReality                 // server->client: switch to a reality (city/forest)
	pktChat                    // client->server: a typed chat line (server adds the name)
	pktCmd                     // client->server: a slash-command line (server runs it)
)

const (
	msgJoin    = "join"
	msgWelcome = "welcome"
	msgSnap    = "snap"
	msgDespawn = "despawn"
	msgInput   = "input"
	msgLog     = "log"
	msgSetName = "setname"
	msgReality = "reality"
	msgChat    = "chat"
	msgCmd     = "cmd"
)

var errShortPacket = errors.New("net: truncated packet")

// Msg is the in-memory message; the wire form is the compact binary above. A
// snap is fully self-describing -- Kind + Pos + Rot + the node's own Extra/
// Strings maps -- so a node syncs any new field by adding a map key, and the
// codec never grows a case for it. ponytail: the maps cost a few bytes of key
// text per packet; intern keys to ids only if bandwidth ever matters.
type Msg struct {
	T        string
	ID       uint64  // entity network id (snap/despawn)
	ParentID uint64  // snap: network id of the parent node (0 = scene root)
	PlayerID string  // join: the client's persistent player id (maps to a Hero)
	Name     string  // setname: the hero name; log: a chat line's sender name ("" = system line)
	New      bool    // welcome: true when this is a fresh hero (prompt for a name)
	Reality  uint8   // welcome/reality: which place is active (core.Reality)
	YourID   uint64  // welcome: the id of your own player
	WorldID  string  // welcome: the world's stable identity (core.WorldIdentity)
	Kind     string  // snap: entity kind
	X, Y     float64 // position (snap/welcome), relative to the parent
	Rot      float64 // snap: rotation
	DX, DY   float64 // input: movement intent
	Seq      uint64  // input: command sequence number
	Attack   bool    // input: attack pressed this frame
	Seed     int64   // welcome: floor-generation seed (shared layout)

	Text    string // log: the line text (a chat line's body when Name is set)
	LogKind uint8  // log: recipient scope / colour (core.LogKind)

	Extra   map[string]float64 // snap: node's numeric synced fields
	Strings map[string]string  // snap: node's text synced fields (e.g. name)
}

// Equal reports whether m and o carry the same fields, comparing the Extra and
// Strings maps by content. The delta broadcast calls this per entity per tick to
// skip an unchanged snapshot; a hand-written field compare avoids dragging
// reflect.DeepEqual (and its allocations) onto that hot path. maps.Equal treats
// nil and empty alike, which is what we want -- a fieldless snap round-trips to a
// nil map either way.
func (m Msg) Equal(o Msg) bool {
	return m.T == o.T &&
		m.ID == o.ID &&
		m.ParentID == o.ParentID &&
		m.PlayerID == o.PlayerID &&
		m.Name == o.Name &&
		m.New == o.New &&
		m.Reality == o.Reality &&
		m.YourID == o.YourID &&
		m.WorldID == o.WorldID &&
		m.Kind == o.Kind &&
		m.X == o.X && m.Y == o.Y &&
		m.Rot == o.Rot &&
		m.DX == o.DX && m.DY == o.DY &&
		m.Seq == o.Seq &&
		m.Attack == o.Attack &&
		m.Seed == o.Seed &&
		m.Text == o.Text &&
		m.LogKind == o.LogKind &&
		maps.Equal(m.Extra, o.Extra) &&
		maps.Equal(m.Strings, o.Strings)
}

func encodeFrame(msgs []Msg) []byte {
	var b []byte
	for _, m := range msgs {
		b = appendMsg(b, m)
	}

	return b
}

// maxDatagram caps a single UDP payload. Bigger frames (a tick with many
// snapshots) are split across several datagrams on message boundaries -- safe
// because every message is self-contained, so any subset decodes on its own.
// 1200 stays under the common 1500-byte Ethernet MTU (minus IP+UDP headers) to
// dodge IP fragmentation, and well under the receiver's read buffer.
// ponytail: fixed cap; path-MTU discovery only if a real deployment needs it.
const maxDatagram = 1200

// encodeFrames encodes msgs into one or more datagrams, each <= maxDatagram
// bytes, breaking only between messages. A single message larger than the cap
// (a long chat line) still gets its own datagram -- the transport can't split a
// message. The old single-frame encode truncated on the receiver's fixed read
// buffer, and a truncated tail made decodeFrame reject the whole frame, so
// every entity froze at once.
func encodeFrames(msgs []Msg) [][]byte {
	var frames [][]byte

	var cur []byte

	for _, m := range msgs {
		enc := appendMsg(nil, m)
		if len(cur) > 0 && len(cur)+len(enc) > maxDatagram {
			frames = append(frames, cur)
			cur = nil
		}

		cur = append(cur, enc...)
	}

	if len(cur) > 0 {
		frames = append(frames, cur)
	}

	return frames
}

func appendMsg(b []byte, m Msg) []byte {
	switch m.T {
	case msgJoin:
		b = append(b, pktJoin)

		return appendStr(b, m.PlayerID)
	case msgWelcome:
		return appendWelcome(b, m)
	case msgReality:
		b = append(b, pktReality)
		b = append(b, m.Reality)

		return appendU64(b, uint64(m.Seed))
	case msgSetName:
		b = append(b, pktSetName)

		return appendStr(b, m.Name)
	case msgChat:
		b = append(b, pktChat)

		return appendStr16(b, m.Text) // chat can exceed 255 bytes (multibyte runes)
	case msgCmd:
		b = append(b, pktCmd)

		return appendStr16(b, m.Text)
	case msgSnap:
		return appendSnap(b, m)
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
		return appendLog(b, m)
	default:
		return b
	}
}

// appendWelcome writes the welcome body (the mirror of decodeWelcome). Split out
// so appendMsg's switch stays under the statement cap.
func appendWelcome(b []byte, m Msg) []byte {
	b = append(b, pktWelcome)
	b = appendU64(b, m.YourID)
	b = appendF64(b, m.X)
	b = appendF64(b, m.Y)
	b = appendU64(b, uint64(m.Seed))
	b = append(b, boolByte(m.New))
	b = append(b, m.Reality)

	return appendStr(b, m.WorldID)
}

// appendLog writes a log line (the mirror of decodeLog): a chat body can exceed
// 255 bytes so the text is 2-byte-length-prefixed; Name is the chat sender ("" =
// a system line, which clients render uncoloured). Clients colour the name
// themselves from it, so no colour crosses the wire.
func appendLog(b []byte, m Msg) []byte {
	b = append(b, pktLog)
	b = appendStr16(b, m.Text)
	b = append(b, m.LogKind)

	return appendStr(b, m.Name)
}

// appendSnap writes the self-describing snap body (the mirror of decodeSnap).
// Split out so appendMsg's switch stays small.
func appendSnap(b []byte, m Msg) []byte {
	b = append(b, pktSnap)
	b = appendStr(b, m.Kind)
	b = appendU64(b, m.ID)
	b = appendU64(b, m.ParentID)
	b = appendF32(b, m.X)
	b = appendF32(b, m.Y)
	b = appendF32(b, m.Rot)
	b = appendFloats(b, m.Extra)

	return appendStrings(b, m.Strings)
}

func decodeFrame(data []byte) ([]Msg, error) {
	c := cursor{b: data}

	var msgs []Msg

	for c.more() {
		m, err := decodeMsg(&c)
		if err != nil {
			return nil, err
		}

		if c.err {
			return nil, errShortPacket
		}

		msgs = append(msgs, m)
	}

	return msgs, nil
}

// decodeMsg reads one message body (the mirror of appendMsg). Split out so
// decodeFrame stays small and the codec's per-tag fields live in one switch.
func decodeMsg(c *cursor) (Msg, error) {
	var m Msg

	switch tag := c.u8(); tag {
	case pktJoin:
		m.T = msgJoin
		m.PlayerID = c.str()
	case pktWelcome:
		m = decodeWelcome(c)
	case pktReality:
		m.T = msgReality
		m.Reality = c.u8()
		m.Seed = int64(c.u64())
	case pktSetName:
		m.T = msgSetName
		m.Name = c.str()
	case pktChat:
		m.T = msgChat
		m.Text = c.str16()
	case pktCmd:
		m.T = msgCmd
		m.Text = c.str16()
	case pktSnap:
		m = decodeSnap(c)
	case pktDespawn:
		m.T = msgDespawn
		m.ID = c.u64()
	case pktInput:
		m.T = msgInput
		m.Seq = c.u64()
		m.DX, m.DY = c.f64(), c.f64()
		m.Attack = c.u8() != 0
	case pktLog:
		m = decodeLog(c)
	default:
		return m, fmt.Errorf("net: unknown packet tag %d", tag)
	}

	return m, nil
}

// decodeWelcome reads the welcome body (the mirror of appendWelcome).
func decodeWelcome(c *cursor) Msg {
	m := Msg{T: msgWelcome}
	m.YourID = c.u64()
	m.X, m.Y = c.f64(), c.f64()
	m.Seed = int64(c.u64())
	m.New = c.u8() != 0
	m.Reality = c.u8()
	m.WorldID = c.str()

	return m
}

// decodeLog reads a log line (the mirror of appendLog).
func decodeLog(c *cursor) Msg {
	m := Msg{T: msgLog}
	m.Text = c.str16()
	m.LogKind = c.u8()
	m.Name = c.str()

	return m
}

// decodeSnap reads the self-describing snap body (everything after the tag).
// Split out so decodeFrame's switch stays small.
func decodeSnap(c *cursor) Msg {
	m := Msg{T: msgSnap}
	m.Kind = c.str()
	m.ID = c.u64()
	m.ParentID = c.u64()
	m.X, m.Y = c.f32(), c.f32()
	m.Rot = c.f32()
	m.Extra = c.floats()
	m.Strings = c.strings()

	return m
}

func boolByte(v bool) byte {
	if v {
		return 1
	}

	return 0
}

func appendU64(b []byte, v uint64) []byte  { return binary.LittleEndian.AppendUint64(b, v) }
func appendF64(b []byte, v float64) []byte { return appendU64(b, math.Float64bits(v)) }

// appendF32 writes a float as 4 bytes instead of 8. Snap positions/rotation and
// Extra values go over the wire this way: a client only draws and interpolates
// them, so float32's ~0.01px precision at world scale is imperceptible, and it
// halves the float bytes of every snap. Inputs and the welcome keep full f64.
func appendF32(b []byte, v float64) []byte {
	return binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(v)))
}

// appendStr writes a 1-byte-length-prefixed string. Kind tags are short ASCII,
// so a byte length is plenty; the codec never needs to know the kinds themselves.
func appendStr(b []byte, s string) []byte {
	return append(append(b, byte(len(s))), s...)
}

// appendStr16 writes a 2-byte-length-prefixed string, for the one field (chat
// text) that can run past the 255-byte ceiling of appendStr.
func appendStr16(b []byte, s string) []byte {
	return append(binary.LittleEndian.AppendUint16(b, uint16(len(s))), s...)
}

// appendFloats writes a 1-byte-count-prefixed string->float map (a snapshot's
// Extra). Order isn't preserved, which is fine: the map is read back by key.
func appendFloats(b []byte, m map[string]float64) []byte {
	b = append(b, byte(len(m)))
	for k, v := range m {
		b = appendStr(b, k)
		b = appendF32(b, v)
	}

	return b
}

// appendStrings writes a 1-byte-count-prefixed string->string map (a snapshot's
// Strings), each value length-prefixed like a Kind tag.
func appendStrings(b []byte, m map[string]string) []byte {
	b = append(b, byte(len(m)))
	for k, v := range m {
		b = appendStr(b, k)
		b = appendStr(b, v)
	}

	return b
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

// f32 reads a 4-byte float back to a float64 (mirror of appendF32), latching err
// on underrun.
func (c *cursor) f32() float64 {
	if c.err || c.i+4 > len(c.b) {
		c.err = true

		return 0
	}

	v := binary.LittleEndian.Uint32(c.b[c.i:])
	c.i += 4

	return float64(math.Float32frombits(v))
}

// floats reads a 1-byte-count-prefixed string->float map. Returns nil for an
// empty map so a fieldless snap round-trips to nil, not an empty map.
func (c *cursor) floats() map[string]float64 {
	n := int(c.u8())
	if n == 0 {
		return nil
	}

	m := make(map[string]float64, n)
	for range n {
		k := c.str()
		m[k] = c.f32()
	}

	return m
}

// strings reads a 1-byte-count-prefixed string->string map (nil when empty).
func (c *cursor) strings() map[string]string {
	n := int(c.u8())
	if n == 0 {
		return nil
	}

	m := make(map[string]string, n)
	for range n {
		k := c.str()
		m[k] = c.str()
	}

	return m
}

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

// str16 reads a 2-byte-length-prefixed string (the chat text); mirror of
// appendStr16.
func (c *cursor) str16() string {
	n := int(c.u16())
	if c.err || c.i+n > len(c.b) {
		c.err = true

		return ""
	}

	s := string(c.b[c.i : c.i+n])
	c.i += n

	return s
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
