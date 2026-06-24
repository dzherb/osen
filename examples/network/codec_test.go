package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCodecRoundTrip(t *testing.T) {
	t.Parallel()

	// One frame exercising every message type, including both snapshot kinds
	// (player carries ack/ping, crate carries vx/vy).
	frame := []Msg{
		{T: msgTypeJoin},
		{T: msgTypeWelcome, YourID: 7, X: 320, Y: 240},
		{T: msgTypeSnap, ID: 7, Kind: kindPlayer, X: 620, Y: 240, Ack: 42, Ping: 0.05},
		{T: msgTypeSnap, ID: 3, Kind: kindCrate, X: 207.5, Y: 160, VX: 42.1, VY: -8.3},
		{T: msgTypeDespawn, ID: 9},
		{T: msgTypeInput, Seq: 5, DX: 1, DY: -1, Drag: true, TX: 100, TY: 50, Ping: 0.03},
	}

	got, err := decodeFrame(encodeFrame(frame))
	require.NoError(t, err)
	assert.Equal(t, frame, got)
}

func TestCodecBatchesSnapshots(t *testing.T) {
	t.Parallel()

	// A tick of snapshots encodes to one frame the decoder unpacks back into the
	// same N messages -- the batching the server relies on.
	tick := []Msg{
		{T: msgTypeSnap, ID: 1, Kind: kindPlayer, X: 1, Y: 2, Ack: 3},
		{T: msgTypeSnap, ID: 2, Kind: kindCrate, X: 4, Y: 5, VX: 6, VY: 7},
		{T: msgTypeSnap, ID: 3, Kind: kindCrate, X: 8, Y: 9},
	}

	got, err := decodeFrame(encodeFrame(tick))
	require.NoError(t, err)
	assert.Equal(t, tick, got)
}

func TestCodecRejectsTruncated(t *testing.T) {
	t.Parallel()

	full := encodeFrame([]Msg{{T: msgTypeWelcome, YourID: 7, X: 1, Y: 2}})

	_, err := decodeFrame(full[:len(full)-3]) // chop a field short
	require.Error(t, err)

	_, err = decodeFrame([]byte{0xFF}) // unknown tag
	require.Error(t, err)
}
