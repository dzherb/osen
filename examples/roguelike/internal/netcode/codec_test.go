package netcode

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/examples/roguelike/internal/core"
)

func TestCodecRoundTrip(t *testing.T) {
	t.Parallel()

	// One of each message type, batched into a single frame. The codec is
	// kind-agnostic (kind is an opaque string), so arbitrary tags round-trip.
	in := []Msg{
		{T: msgJoin, PlayerID: "a1b2c3d4"},
		{
			T: msgWelcome, YourID: 7, X: 100, Y: 200,
			Seed: -123456789, New: true, Reality: 1, WorldID: "w-abc123",
		},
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
		{T: msgLog, Text: "on my way", Name: "Lyra"},
		{T: msgChat, Text: "hello team, on my way"},
		{T: msgCmd, Text: "/rerun"},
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

// TestCodecChatOver255Bytes guards the reason chat uses a 2-byte length prefix:
// a max-length line of multibyte runes runs well past the 255-byte ceiling of
// the 1-byte appendStr, which would corrupt the length and truncate the text.
func TestCodecChatOver255Bytes(t *testing.T) {
	t.Parallel()

	text := strings.Repeat("あ", core.ChatMaxLen) // 100 runes x 3 bytes = 300 > 255
	require.Greater(t, len(text), 255)

	out, err := decodeFrame(encodeFrame([]Msg{{T: msgChat, Text: text}}))
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Equal(t, text, out[0].Text)
}

// TestEncodeFramesSplitsAndPreservesAll checks that a snapshot batch too big for
// one datagram is split into several that each fit under the cap, and that
// decoding them all back reproduces every message -- the fix for entities
// freezing once the batch overran the receiver's read buffer.
func TestEncodeFramesSplitsAndPreservesAll(t *testing.T) {
	t.Parallel()

	in := make([]Msg, 0, 200)
	for i := range 200 { // 200 snaps far exceed one 1200-byte datagram
		in = append(in, Msg{T: msgSnap, Kind: "pickup", ID: uint64(i), X: float64(i), Y: 1})
	}

	frames := encodeFrames(in)
	require.Greater(t, len(frames), 1, "batch should split across datagrams")

	var out []Msg

	for _, f := range frames {
		require.LessOrEqual(t, len(f), maxDatagram)

		msgs, err := decodeFrame(f)
		require.NoError(t, err)

		out = append(out, msgs...)
	}

	assert.Equal(t, in, out)
}

// TestMsgEqual covers the delta-broadcast compare: identical snaps match, any
// changed field (scalar or map content) doesn't, and a nil map equals an empty
// one (a fieldless snap round-trips to nil, so the two must compare equal).
func TestMsgEqual(t *testing.T) {
	t.Parallel()

	base := Msg{
		T: msgSnap, Kind: "enemy", ID: 7, ParentID: 3,
		X: 1, Y: 2, Rot: 0.5,
		Extra:   map[string]float64{"state": 2},
		Strings: map[string]string{"name": "grub"},
	}

	same := Msg{
		T: msgSnap, Kind: "enemy", ID: 7, ParentID: 3,
		X: 1, Y: 2, Rot: 0.5,
		Extra:   map[string]float64{"state": 2},
		Strings: map[string]string{"name": "grub"},
	}
	assert.True(t, base.Equal(same), "identical snaps are equal")

	moved := base
	moved.X = 9
	assert.False(t, base.Equal(moved), "position change is not equal")

	restated := base
	restated.Extra = map[string]float64{"state": 3}
	assert.False(t, base.Equal(restated), "Extra content change is not equal")

	renamed := base
	renamed.Strings = map[string]string{"name": "worm"}
	assert.False(t, base.Equal(renamed), "Strings content change is not equal")

	// nil and empty maps must compare equal, matching the decoder (no fields -> nil).
	nilMaps := Msg{T: msgSnap, ID: 7}
	emptyMaps := Msg{T: msgSnap, ID: 7, Extra: map[string]float64{}, Strings: map[string]string{}}
	assert.True(t, nilMaps.Equal(emptyMaps), "nil and empty maps are equal")
}

// TestSnapFloatsAreFloat32 pins the snap wire format to 4-byte floats: 1<<24 + 1
// is the first integer float32 can't represent, so it comes back rounded --
// proof positions/Extra ride f32 (a saving of 4 bytes per float per snap). World
// coordinates never approach 16M, so the precision loss is never visible.
func TestSnapFloatsAreFloat32(t *testing.T) {
	t.Parallel()

	const big = float64(1<<24) + 1 // 16777217 -> rounds to 16777216 in float32

	in := Msg{T: msgSnap, ID: 1, Kind: "e", X: big, Extra: map[string]float64{"v": big}}

	out, err := decodeFrame(encodeFrame([]Msg{in}))
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Equal(t, float64(1<<24), out[0].X, "snap X rides 4-byte float32")
	assert.Equal(t, float64(1<<24), out[0].Extra["v"], "Extra values ride 4-byte float32")
}
