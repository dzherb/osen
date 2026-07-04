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

// TestDespawnClearsLastSeen checks despawn frees both the spawned entry and
// its lastSeen entry -- forgetting only the first would leak one map entry per
// entity for the life of the reality, on top of any churn (enemies, pickups)
// that spawns and despawns repeatedly within it.
func TestDespawnClearsLastSeen(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(1, 1)
	eng.Network = engine.NewNetworkInterpolator(0)

	node := engine.InitNode(&engine.BaseNode{})

	g := &ClientGame{
		Engine:    eng,
		spawned:   map[uint64]engine.Node{7: node},
		lastSeen:  map[uint64]float64{7: eng.Now()},
		despawned: map[uint64]float64{},
	}

	g.despawn(7)

	assert.NotContains(t, g.spawned, uint64(7))
	assert.NotContains(t, g.lastSeen, uint64(7), "lastSeen must not outlive the entity")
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

// TestSweepStaleDropsQuietEntities checks the client-side backstop: an entity
// with no snapshot in over staleTimeout is dropped locally, one still
// comfortably within the window and one freshly seen are both left alone, and
// the local player is never swept (it has no lastSeen entry of its own, since
// reconcileLocal never touches the map).
//
// The "not yet stale" case is seeded a full second inside the window rather
// than right at staleTimeout: sweepStale compares against a fresh g.Now(), and
// real wall-clock time passes between seeding the map and that call, so an
// exact-boundary seed would make the window comparison flaky.
func TestSweepStaleDropsQuietEntities(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(1, 1)
	eng.Network = engine.NewNetworkInterpolator(0)

	stale := engine.InitNode(&engine.BaseNode{})
	withinWindow := engine.InitNode(&engine.BaseNode{})
	fresh := engine.InitNode(&engine.BaseNode{})
	local := engine.InitNode(&engine.BaseNode{})

	g := &ClientGame{
		Engine:  eng,
		localID: 99,
		spawned: map[uint64]engine.Node{1: stale, 2: withinWindow, 3: fresh, 99: local},
		lastSeen: map[uint64]float64{
			1: eng.Now() - staleTimeout - 1, // past the window: stale
			2: eng.Now() - staleTimeout + 1, // a second inside the window: not yet stale
			3: eng.Now(),                    // just seen
		},
		despawned: map[uint64]float64{},
	}

	g.sweepStale()

	assert.NotContains(t, g.spawned, uint64(1), "quiet past staleTimeout is dropped")
	assert.Contains(t, g.spawned, uint64(2), "quiet but still within the window is not yet dropped")
	assert.Contains(t, g.spawned, uint64(3), "recently seen is kept")
	assert.Contains(t, g.spawned, uint64(99), "local player is exempt from the sweep")

	assert.False(t, g.recentlyDespawned(1),
		"a timeout drop must not block a later snapshot from re-spawning it -- "+
			"the entity may still be alive on the server, we just stopped hearing from it")
}

// TestTimeoutDropAllowsResurrectionButServerDespawnDoesNot is the direct
// contrast the sweepStale doc comment promises: dropping an entity for going
// quiet (sweepStale/dropLocal) must let a late snapshot re-spawn it, since the
// server never confirmed it's gone -- only a real msgDespawn (despawn) should
// invoke the recentlyDespawned guard and block a late snapshot as a
// resurrection.
func TestTimeoutDropAllowsResurrectionButServerDespawnDoesNot(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(1, 1)
	eng.Network = engine.NewNetworkInterpolator(0)

	timedOut := engine.InitNode(&engine.BaseNode{})
	confirmed := engine.InitNode(&engine.BaseNode{})

	g := &ClientGame{
		Engine:    eng,
		spawned:   map[uint64]engine.Node{1: timedOut, 2: confirmed},
		lastSeen:  map[uint64]float64{1: eng.Now(), 2: eng.Now()},
		despawned: map[uint64]float64{},
	}

	g.dropLocal(1) // as sweepStale would on a timeout
	g.despawn(2)   // as handleMsg would on a real server msgDespawn

	assert.False(t, g.recentlyDespawned(1), "timeout drop leaves the id free for a late snapshot")
	assert.True(t, g.recentlyDespawned(2), "a confirmed despawn blocks a late snapshot")
}

// TestApplySnapshotOneShotNeverTrackedOrSwept checks a one-shot kind (blood,
// telegraphs) is spawned once and then left entirely alone: applySnapshot
// never adds it to spawned or lastSeen, so sweepStale can't touch it no matter
// how long it's been since its birth snapshot -- it runs its own life and
// frees itself.
func TestApplySnapshotOneShotNeverTrackedOrSwept(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(1, 1)
	eng.Network = engine.NewNetworkInterpolator(0)
	eng.Scenes.Goto(engine.NewScene())

	reg := engine.NewSpawnRegistry()
	reg.Register("blood", func() engine.Synchronizable {
		return engine.InitNode(&fakeOneShot{fakeSync{kind: "blood"}})
	})

	g := &ClientGame{
		Engine:    eng,
		reg:       reg,
		spawned:   map[uint64]engine.Node{},
		lastSeen:  map[uint64]float64{},
		despawned: map[uint64]float64{},
	}

	g.applySnapshot(Msg{ID: 5, Kind: "blood"})

	assert.NotContains(t, g.spawned, uint64(5), "one-shot is never tracked in spawned")
	assert.NotContains(t, g.lastSeen, uint64(5), "one-shot never gets a lastSeen entry")

	// Fast-forward well past staleTimeout and sweep: nothing to find, nothing happens.
	g.lastSeen[5] = eng.Now() - staleTimeout - 100
	g.sweepStale()
	assert.NotContains(t, g.spawned, uint64(5), "still absent -- sweepStale only walks g.spawned")
}
