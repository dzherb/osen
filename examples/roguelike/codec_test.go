package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCodecRoundTrip(t *testing.T) {
	t.Parallel()

	// One of each message type, batched into a single frame.
	in := []Msg{
		{T: msgJoin},
		{T: msgWelcome, YourID: 7, X: 100, Y: 200},
		{T: msgSnap, ID: 7, Kind: kindPlayer, X: 1.5, Y: -2.5, Ack: 42},
		{T: msgInput, Seq: 9, DX: -1, DY: 1},
		{T: msgDespawn, ID: 7},
	}

	out, err := decodeFrame(encodeFrame(in))
	require.NoError(t, err)
	require.Len(t, out, len(in))

	assert.Equal(t, in, out)
}

func TestCodecRejectsTruncated(t *testing.T) {
	t.Parallel()

	full := encodeFrame([]Msg{{T: msgWelcome, YourID: 1, X: 3, Y: 4}})

	_, err := decodeFrame(full[:len(full)-3]) // chop off mid-field
	assert.ErrorIs(t, err, errShortPacket)
}

func TestCodecRejectsUnknownTag(t *testing.T) {
	t.Parallel()

	_, err := decodeFrame([]byte{0xFF})
	assert.Error(t, err)
}
