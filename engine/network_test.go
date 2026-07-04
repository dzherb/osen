package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// syncNode is a minimal Synchronizable used only in network tests.
type syncNode struct {
	BaseNode
	snap      Snapshot
	authority Authority
}

func newSyncNode(auth Authority) *syncNode          { return InitNode(&syncNode{authority: auth}) }
func (n *syncNode) NetworkSnapshot() Snapshot       { return n.snap }
func (n *syncNode) ApplyNetworkSnapshot(s Snapshot) { n.snap = s }
func (n *syncNode) Authority() Authority            { return n.authority }

// --- SnapshotBuffer ---

func TestSnapshotBufferEmpty(t *testing.T) {
	t.Parallel()

	var buf SnapshotBuffer

	_, ok := buf.Sample(0, 0)
	assert.False(t, ok)
}

func TestSnapshotBufferSingle(t *testing.T) {
	t.Parallel()

	var buf SnapshotBuffer

	snap := Snapshot{Kind: "player", Pos: Vector2{1, 2}}
	buf.Push(0, snap)
	got, ok := buf.Sample(0, 0)
	require.True(t, ok)
	assert.Equal(t, snap, got)
}

func TestSnapshotBufferInterpolation(t *testing.T) {
	t.Parallel()

	var buf SnapshotBuffer

	buf.Push(0, Snapshot{Pos: Vector2{0, 0}})
	buf.Push(1, Snapshot{Pos: Vector2{10, 0}})
	got, ok := buf.Sample(0.5, 0)
	require.True(t, ok)
	assert.InDelta(t, 5.0, got.Pos.X, 1e-9)
}

func TestSnapshotBufferExtraInterpolation(t *testing.T) {
	t.Parallel()

	var buf SnapshotBuffer

	buf.Push(0, Snapshot{Extra: map[string]float64{"hp": 100}})
	buf.Push(1, Snapshot{Extra: map[string]float64{"hp": 50}})
	got, ok := buf.Sample(0.5, 0)
	require.True(t, ok)
	assert.InDelta(t, 75.0, got.Extra["hp"], 1e-9)
}

func TestSnapshotBufferCapsAtMaxSize(t *testing.T) {
	t.Parallel()

	var buf SnapshotBuffer

	for i := range snapshotBufferSize + 2 {
		buf.Push(float64(i), Snapshot{Pos: Vector2{float64(i), 0}})
	}

	assert.Len(t, buf.entries, snapshotBufferSize)
	// oldest entry should be gone; earliest retained starts at offset 2
	assert.Equal(t, 2.0, buf.entries[0].receivedAt)
}

func TestSnapshotBufferBeforeRange(t *testing.T) {
	t.Parallel()

	var buf SnapshotBuffer

	buf.Push(5, Snapshot{Pos: Vector2{5, 0}})
	buf.Push(10, Snapshot{Pos: Vector2{10, 0}})
	got, ok := buf.Sample(0, 0) // before first entry
	require.True(t, ok)
	assert.Equal(t, Vector2{5, 0}, got.Pos)
}

func TestSnapshotBufferAfterRange(t *testing.T) {
	t.Parallel()

	var buf SnapshotBuffer

	buf.Push(0, Snapshot{Pos: Vector2{0, 0}})
	buf.Push(1, Snapshot{Pos: Vector2{10, 0}})
	got, ok := buf.Sample(99, 0) // past last entry
	require.True(t, ok)
	assert.Equal(t, Vector2{10, 0}, got.Pos)
}

func TestSnapshotBufferTeleportSnaps(t *testing.T) {
	t.Parallel()

	var buf SnapshotBuffer

	buf.Push(0, Snapshot{Pos: Vector2{0, 0}})
	buf.Push(1, Snapshot{Pos: Vector2{1000, 0}}) // a room jump, not a walk
	got, ok := buf.Sample(0.5, 200)
	require.True(t, ok)
	assert.Equal(t, Vector2{1000, 0}, got.Pos) // snapped, not lerped to 500
}

// --- SpawnRegistry ---

func TestSpawnRegistryHit(t *testing.T) {
	t.Parallel()

	reg := NewSpawnRegistry()
	reg.Register("player", func() Synchronizable { return newSyncNode(AuthorityServer) })
	node, ok := reg.Spawn("player")
	require.True(t, ok)
	assert.Equal(t, AuthorityServer, node.Authority())
}

func TestSpawnRegistryMiss(t *testing.T) {
	t.Parallel()

	reg := NewSpawnRegistry()
	_, ok := reg.Spawn("unknown")
	assert.False(t, ok)
}

// --- NetworkInterpolator ---

func TestNetworkInterpolatorAppliesRemote(t *testing.T) {
	t.Parallel()

	ni := NewNetworkInterpolator(0.1)
	node := newSyncNode(AuthorityRemote)
	ni.Register(node)
	ni.Receive(node.ID(), 0, Snapshot{Pos: Vector2{0, 0}})
	ni.Receive(node.ID(), 1, Snapshot{Pos: Vector2{10, 0}})

	// renderTime = 0.5 - 0.1 = 0.4 → Pos.X = 4
	ni.Step(0.5)
	assert.InDelta(t, 4.0, node.snap.Pos.X, 1e-9)
}

func TestNetworkInterpolatorSkipsServer(t *testing.T) {
	t.Parallel()

	ni := NewNetworkInterpolator(0)
	node := newSyncNode(AuthorityServer)
	ni.Register(node)
	ni.Receive(node.ID(), 0, Snapshot{Pos: Vector2{99, 0}})
	ni.Step(0)
	// AuthorityServer nodes are not overwritten by interpolation
	assert.Equal(t, Vector2{0, 0}, node.snap.Pos)
}

func TestNetworkInterpolatorUnregister(t *testing.T) {
	t.Parallel()

	ni := NewNetworkInterpolator(0)
	node := newSyncNode(AuthorityRemote)
	ni.Register(node)
	ni.Unregister(node.ID())
	ni.Receive(node.ID(), 0, Snapshot{Pos: Vector2{5, 0}})
	ni.Step(0) // should not panic or apply anything
	assert.Equal(t, Vector2{0, 0}, node.snap.Pos)
}
