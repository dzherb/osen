package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Wire codec: a self-contained binary encoding for each UDP datagram. Unlike a
// stream codec (gob), every message carries everything needed to decode it on
// its own, so a lost or reordered datagram never desyncs the rest -- the exact
// reason gob can't ride UDP. A message is a 1-byte type tag followed by only
// that type's fields; a datagram (frame) is messages concatenated, read until
// the bytes run out.
//
// ponytail: fixed-width fields (float64/uint64), no varints or zero-omission. A
// bit bigger than it has to be (~42 B per snapshot), but trivial and fast; add
// varints only if bandwidth ever actually bites.
const (
	pktJoin    byte = iota + 1 // client→server: ask to join (no fields)
	pktWelcome                 // server→client: YourID + spawn position
	pktSnap                    // server→client: one entity's state
	pktDespawn                 // server→client: an entity left
	pktInput                   // client→server: movement intent
)

// Entity kind as one byte instead of a string per snapshot.
const (
	kindCodePlayer byte = iota
	kindCodeCrate
)

var errShortPacket = errors.New("net: truncated packet")

func kindCode(k string) byte {
	if k == kindCrate {
		return kindCodeCrate
	}

	return kindCodePlayer
}

func kindName(c byte) string {
	if c == kindCodeCrate {
		return kindCrate
	}

	return kindPlayer
}

// encodeFrame packs a batch of messages into one datagram payload.
func encodeFrame(msgs []Msg) []byte {
	var b []byte
	for _, m := range msgs {
		b = appendMsg(b, m)
	}

	return b
}

func appendMsg(b []byte, m Msg) []byte {
	switch m.T {
	case msgTypeJoin:
		return append(b, pktJoin)
	case msgTypeWelcome:
		b = append(b, pktWelcome)
		b = appendU64(b, m.YourID)
		b = appendF64(b, m.X)

		return appendF64(b, m.Y)
	case msgTypeSnap:
		b = append(b, pktSnap)
		b = appendU64(b, m.ID)
		b = append(b, kindCode(m.Kind))
		b = appendF64(b, m.X)
		b = appendF64(b, m.Y)

		if m.Kind == kindCrate {
			b = appendF64(b, m.VX)

			return appendF64(b, m.VY)
		}

		b = appendU64(b, m.Ack)

		return appendF64(b, m.Ping)
	case msgTypeDespawn:
		b = append(b, pktDespawn)

		return appendU64(b, m.ID)
	case msgTypeInput:
		b = append(b, pktInput)
		b = appendU64(b, m.Seq)
		b = appendF64(b, m.DX)
		b = appendF64(b, m.DY)
		b = appendBool(b, m.Drag)
		b = appendF64(b, m.TX)
		b = appendF64(b, m.TY)

		return appendF64(b, m.Ping)
	default:
		return b
	}
}

// decodeFrame unpacks every message in a datagram payload.
func decodeFrame(data []byte) ([]Msg, error) {
	c := cursor{b: data}

	var msgs []Msg

	for c.more() {
		var m Msg

		switch tag := c.u8(); tag {
		case pktJoin:
			m.T = msgTypeJoin
		case pktWelcome:
			m.T = msgTypeWelcome
			m.YourID = c.u64()
			m.X, m.Y = c.f64(), c.f64()
		case pktSnap:
			m.T = msgTypeSnap
			m.ID = c.u64()
			m.Kind = kindName(c.u8())
			m.X, m.Y = c.f64(), c.f64()

			if m.Kind == kindCrate {
				m.VX, m.VY = c.f64(), c.f64()
			} else {
				m.Ack = c.u64()
				m.Ping = c.f64()
			}
		case pktDespawn:
			m.T = msgTypeDespawn
			m.ID = c.u64()
		case pktInput:
			m.T = msgTypeInput
			m.Seq = c.u64()
			m.DX, m.DY = c.f64(), c.f64()
			m.Drag = c.boolean()
			m.TX, m.TY = c.f64(), c.f64()
			m.Ping = c.f64()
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

func appendBool(b []byte, v bool) []byte {
	if v {
		return append(b, 1)
	}

	return append(b, 0)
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

func (c *cursor) f64() float64  { return math.Float64frombits(c.u64()) }
func (c *cursor) boolean() bool { return c.u8() != 0 }
