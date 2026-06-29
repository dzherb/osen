package netcode

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/engine"
)

// TestRecentlyDespawnedGuard checks the resurrection guard: a just-despawned
// network id is remembered (so a reordered late snapshot is ignored), while an
// id we never despawned is not.
func TestRecentlyDespawnedGuard(t *testing.T) {
	t.Parallel()

	g := &ClientGame{Engine: engine.NewEngine(1, 1), despawned: map[uint64]float64{}}

	assert.False(t, g.recentlyDespawned(42), "unknown id is not blocked")

	g.rememberDespawn(42)

	assert.True(t, g.recentlyDespawned(42), "a just-despawned id is blocked")
	assert.False(t, g.recentlyDespawned(43), "an unrelated id stays unblocked")
}

// TestClientClose checks graceful teardown: Close stops both loops (closing the
// socket unblocks readLoop's Read; the done channel ends writeLoop) and is
// idempotent (a second Close doesn't panic on the already-closed channel/socket).
func TestClientClose(t *testing.T) {
	t.Parallel()

	// A throwaway UDP peer to dial; it never reads, so the client's writes just
	// vanish (UDP), which is all this test needs.
	srv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)

	defer func() { _ = srv.Close() }()

	conn, err := net.DialUDP("udp", nil, srv.LocalAddr().(*net.UDPAddr))
	require.NoError(t, err)

	g := &ClientGame{
		conn:  conn,
		outCh: make(chan Msg, 1),
		done:  make(chan struct{}),
	}

	stopped := make(chan struct{}, 2)

	go func() { g.writeLoop(); stopped <- struct{}{} }()
	go func() { g.readLoop(); stopped <- struct{}{} }()

	g.Close()
	g.Close() // idempotent

	for range 2 {
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Fatal("a client goroutine did not stop after Close")
		}
	}
}
