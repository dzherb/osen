package netcode

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
	"osen/examples/roguelike/internal/world"
)

// TestDiscoveryRoundTrip checks the LAN discovery wire format both ways: the
// server's reply for a named host hero parses back into the right LANServer,
// dialing the sender IP at the advertised port.
func TestDiscoveryRoundTrip(t *testing.T) {
	t.Parallel()

	w := world.NewWorld("Dungeon")
	pid := core.PlayerIdentity("host-1")
	world.NameHero(w, pid, player.New(), "Conan")

	s := &Server{world: w, peers: &peers{hostHero: pid}}

	srv, ok := parseReply(s.discoveryInfo(7777), net.IPv4(192, 168, 1, 5))
	require.True(t, ok)
	assert.Equal(t, "192.168.1.5:7777", srv.Addr)
	assert.Equal(t, "Dungeon", srv.World)
	assert.Equal(t, "Conan", srv.Hero)
}

// TestDiscoveryNoHero covers a world whose host hasn't picked a name yet: the
// reply still parses, with an empty Hero (the menu then shows the world alone).
func TestDiscoveryNoHero(t *testing.T) {
	t.Parallel()

	s := &Server{world: world.NewWorld("Fresh"), peers: &peers{}} // no hostHero set

	srv, ok := parseReply(s.discoveryInfo(9000), net.IPv4(10, 0, 0, 2))
	require.True(t, ok)
	assert.Equal(t, "10.0.0.2:9000", srv.Addr)
	assert.Equal(t, "Fresh", srv.World)
	assert.Empty(t, srv.Hero)
}

// TestParseReplyRejects covers payloads that aren't a well-formed reply.
func TestParseReplyRejects(t *testing.T) {
	t.Parallel()

	ip := net.IPv4(127, 0, 0, 1)

	for _, b := range [][]byte{
		[]byte(discoveryProbe),             // a probe, not a reply
		[]byte(discoveryReply + "world"),   // missing port/hero fields
		[]byte(discoveryReply + "x\nw\nh"), // non-numeric port
		nil,
	} {
		_, ok := parseReply(b, ip)
		assert.False(t, ok)
	}
}
