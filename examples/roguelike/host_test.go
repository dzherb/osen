package main

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFreeUDPAddrFallsBackWhenBusy guards the host-vs-join bug: if the port is
// already bound, freeUDPAddr must pick a different free port (keeping the host)
// rather than hand back an address that can't bind -- which is how the child
// died on bind and connectClient joined the pre-existing server. It occupies the
// port on all interfaces, matching how the server binds.
func TestFreeUDPAddrFallsBackWhenBusy(t *testing.T) {
	t.Parallel()

	l, err := net.ListenPacket("udp", ":0")
	require.NoError(t, err)

	defer func() { _ = l.Close() }()

	_, port, err := net.SplitHostPort(l.LocalAddr().String())
	require.NoError(t, err)

	got, err := freeUDPAddr("localhost:" + port)
	require.NoError(t, err)
	assert.NotEqual(t, "localhost:"+port, got) // picked a different port

	host, _, err := net.SplitHostPort(got)
	require.NoError(t, err)
	assert.Equal(t, "localhost", host) // host preserved so the client can dial it
}

// TestFreeUDPAddrKeepsRequestedWhenFree keeps the requested address when its port
// is free, so the common case still lands on the default addr.
func TestFreeUDPAddrKeepsRequestedWhenFree(t *testing.T) {
	t.Parallel()

	l, err := net.ListenPacket("udp", ":0")
	require.NoError(t, err)

	_, port, err := net.SplitHostPort(l.LocalAddr().String())
	require.NoError(t, err)
	require.NoError(t, l.Close()) // release it so freeUDPAddr sees it free

	got, err := freeUDPAddr("localhost:" + port)
	require.NoError(t, err)
	assert.Equal(t, "localhost:"+port, got)
}
