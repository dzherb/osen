package netcode

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCodecRoundTrip(t *testing.T) {
	t.Parallel()

	// One of each message type, batched into a single frame. The codec is
	// kind-agnostic (kind is an opaque string), so arbitrary tags round-trip.
	in := []Msg{
		{T: msgJoin, PlayerID: "a1b2c3d4"},
		{T: msgWelcome, YourID: 7, X: 100, Y: 200, Seed: -123456789, New: true, Reality: 1},
		{T: msgReality, Reality: 1, Seed: 42},
		{T: msgSetName, Name: "Lyra"},
		{
			T: msgSnap, ID: 7, Kind: "player", X: 1.5, Y: -2.5, Rot: 0.25,
			Extra: map[string]float64{
				"state": 1,
				"hp":    12,
				"ack":   42,
				"fx":    1,
				"fy":    -1,
				"atk":   3,
			},
			Strings: map[string]string{"name": "Lyra"},
		},
		{T: msgSnap, ID: 8, Kind: "shooter", X: 3, Y: 4, Extra: map[string]float64{"state": 2}},
		{T: msgSnap, ID: 9, Kind: "shot", X: 5, Y: 6},
		{
			T: msgSnap, ID: 10, ParentID: 8, Kind: "blood", X: 9, Y: 9,
			Extra: map[string]float64{"dx": -1, "dy": 0, "intensity": 2},
		},
		{T: msgInput, Seq: 9, DX: -1, DY: 1, Attack: true},
		{T: msgDespawn, ID: 7},
		{T: msgLog, Text: "Player 7 joined", LogKind: 1},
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

	// A snap truncated inside its (length-prefixed) kind string must also fail.
	snap := encodeFrame([]Msg{{T: msgSnap, ID: 1, Kind: "player", X: 1, Y: 2}})
	_, err = decodeFrame(snap[:3]) // tag + len byte + 1 of "player"
	assert.ErrorIs(t, err, errShortPacket)
}

func TestCodecRejectsUnknownTag(t *testing.T) {
	t.Parallel()

	_, err := decodeFrame([]byte{0xFF})
	assert.Error(t, err)
}
