package netcode

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/level"
	"osen/examples/roguelike/internal/player"
)

// TestServerHostPlayers checks the co-op host hands the reality director only
// the spawned players -- a peer still in character creation (not in the tree) is
// left out, so a mid-creation switch doesn't drag it onto the map.
func TestServerHostPlayers(t *testing.T) { //nolint:paralleltest // toggles the global core.Headless
	core.Headless = true

	eng := engine.NewEngine(level.ViewW, level.ViewH)
	scene := engine.NewScene()
	eng.Scenes.Goto(scene)

	spawned := player.New()
	creating := player.New() // never added to a scene: still naming

	scene.AddChild(spawned)

	p := &peers{clients: map[string]*udpClient{}}
	p.clients["a"] = &udpClient{player: spawned}
	p.clients["b"] = &udpClient{player: creating}

	got := (&serverHost{s: &Server{eng: eng, peers: p}}).Players()
	require.Len(t, got, 1, "only the spawned player travels")
	assert.Same(t, spawned, got[0])
}

// TestRemoveByName covers /kick's roster surgery: case-insensitive match, the
// exceptKey guard (host can't self-kick on a name collision), and duplicate
// names (kicks all of them). Names aren't unique, so this must handle several.
func TestRemoveByName(t *testing.T) { //nolint:paralleltest // toggles the global core.Headless
	core.Headless = true

	named := func(name string) *udpClient {
		pl := player.New()
		pl.SetUsername(name)

		return &udpClient{player: pl}
	}

	p := &peers{clients: map[string]*udpClient{
		"host": named("Bob"), // the caller -- protected by exceptKey
		"a":    named("bob"), // same name, different case -> matches
		"b":    named("BOB"), // ditto
		"c":    named("Alice"),
	}}

	gone := p.removeByName("bob", "host")
	assert.Len(t, gone, 2, "both other bobs kicked, case-insensitively")
	assert.Len(t, p.clients, 2, "host and Alice remain")
	assert.NotNil(t, p.clients["host"], "caller never self-kicked")
	assert.NotNil(t, p.clients["c"], "non-match untouched")

	assert.Empty(t, p.removeByName("nobody", "host"), "no match -> nothing removed")
}

// TestKickSelf checks the host kicking their own name gets the "can't kick
// yourself" reply, not a misleading "no player named ..." (removeByName skips
// the caller, so a self-target otherwise looks like a miss).
func TestKickSelf(t *testing.T) { //nolint:paralleltest // toggles the global core.Headless
	core.Headless = true

	loopback := func() *net.UDPConn {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close() })

		return c
	}

	srv := loopback()
	cli := loopback()
	cliAddr := cli.LocalAddr().(*net.UDPAddr)

	host := player.New()
	host.SetUsername("Bob")
	host.SetIdentity("host-id")

	p := &peers{conn: srv, clients: map[string]*udpClient{}, hostHero: "host-id"}
	p.clients[cliAddr.String()] = &udpClient{addr: cliAddr, player: host}

	s := &Server{peers: p}
	s.kick(cliAddr, "bob") // case-insensitive match on the caller's own name

	require.NoError(t, cli.SetReadDeadline(time.Now().Add(time.Second)))

	buf := make([]byte, 2048)

	n, _, err := cli.ReadFromUDP(buf)
	require.NoError(t, err)

	msgs, err := decodeFrame(buf[:n])
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	assert.Equal(t, i18n.T("hero.kick_self"), msgs[0].Text)

	assert.Len(t, p.clients, 1, "the host is never removed")
}

// fakeSync is a minimal server-authority Synchronizable for the collector tests.
type fakeSync struct {
	engine.BaseNode

	kind string
}

func (f *fakeSync) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: f.kind, Pos: f.Transform().Position}
}
func (f *fakeSync) ApplyNetworkSnapshot(engine.Snapshot) {}
func (f *fakeSync) Authority() engine.Authority          { return engine.AuthorityServer }

// fakeOneShot adds the OneShot marker (an embed would share BaseNode), so it's a
// separate type rather than a flag.
type fakeOneShot struct{ fakeSync }

func (f *fakeOneShot) OneShot() {}

// collect runs one broadcast pass over root, threading announced like the Server
// does, and returns the snap kinds emitted plus the next announced set.
func collect(
	root engine.Node,
	announced map[uint64]bool,
) (kinds []string, nextAnnounced map[uint64]bool) {
	sc := snapCollector{cur: map[uint64]bool{}, seen: map[uint64]bool{}, announced: announced}
	sc.walk(root)

	for _, m := range append(sc.oneShots, sc.persist...) {
		if m.T == msgSnap {
			kinds = append(kinds, m.Kind)
		}
	}

	return kinds, sc.seen
}

func TestSnapCollectorOneShotAnnouncedOnce(t *testing.T) {
	t.Parallel()

	root := engine.NewGroup()
	root.AddChild(engine.InitNode(&fakeSync{kind: "player"})) // persistent: every tick
	blood := engine.InitNode(&fakeOneShot{fakeSync{kind: "blood"}})
	root.AddChild(blood)

	// First pass: both the persistent node and the fresh one-shot are sent.
	kinds, announced := collect(root, map[uint64]bool{})
	assert.ElementsMatch(t, []string{"player", "blood"}, kinds)

	// Second pass (one-shot still alive): only the persistent node is re-sent;
	// the blood isn't announced again.
	kinds, announced = collect(root, announced)
	assert.Equal(t, []string{"player"}, kinds)
	assert.Len(t, announced, 1, "live one-shot stays remembered")

	// Once the one-shot leaves the tree, its id is pruned from announced, so the
	// set can't grow without bound across a long session.
	root.RemoveChild(blood)

	kinds, announced = collect(root, announced)
	assert.Equal(t, []string{"player"}, kinds)
	assert.Empty(t, announced, "expired one-shot should be forgotten")
}

// TestSnapChangedDetectsStateNotJustPosition guards the delta filter: an
// unchanged snap is skipped, but a move OR a synced-field change (an enemy that
// holds its ground while switching attack state) resends.
func TestSnapChangedDetectsStateNotJustPosition(t *testing.T) {
	t.Parallel()

	s := &Server{lastSnap: map[uint64]Msg{}}
	m := Msg{T: msgSnap, ID: 1, X: 5, Extra: map[string]float64{"state": 2}}

	assert.True(t, s.snapChanged(m), "never-sent id is changed")
	s.lastSnap[m.ID] = m
	assert.False(t, s.snapChanged(m), "identical snap is skipped")

	moved := m
	moved.X = 6
	assert.True(t, s.snapChanged(moved), "moved position resends")

	restated := m
	restated.Extra = map[string]float64{"state": 3}
	assert.True(t, s.snapChanged(restated), "changed state resends even while still")
}

// TestRefreshDueIsPhasedByID checks the keepalive staggers across ticks by id,
// so idle objects don't all resend on the same tick.
func TestRefreshDueIsPhasedByID(t *testing.T) {
	t.Parallel()

	s := &Server{tick: snapRefreshTicks}
	assert.True(t, s.refreshDue(0))
	assert.False(t, s.refreshDue(1), "id 1 refreshes a different tick than id 0")

	s.tick = snapRefreshTicks - 1
	assert.True(t, s.refreshDue(1))
	assert.False(t, s.refreshDue(0))
}

// TestQueueDespawnResendsAcrossTicks checks a despawn goes out on
// despawnResends consecutive broadcasts, not just once -- the whole point
// being that losing any single one of those datagrams still leaves the client
// caught up by the next tick.
func TestQueueDespawnResendsAcrossTicks(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(level.ViewW, level.ViewH)
	eng.Scenes.Goto(engine.NewScene())

	s := &Server{
		eng:            eng,
		peers:          &peers{clients: map[string]*udpClient{}},
		lastIDs:        map[uint64]bool{},
		lastSnap:       map[uint64]Msg{},
		announced:      map[uint64]bool{},
		pendingDespawn: map[uint64]int{},
	}

	s.queueDespawn(42)

	for i := range despawnResends {
		require.Contains(t, s.pendingDespawn, uint64(42), "still pending before tick %d", i)
		s.broadcast()
	}

	assert.NotContains(t, s.pendingDespawn, uint64(42), "forgotten once its resends run out")
}
