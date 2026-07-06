package pickup

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// TestMain runs the whole package headless, so New() builds pickups without
// touching ebiten (no GPU in CI).
func TestMain(m *testing.M) {
	core.Headless = true

	os.Exit(m.Run())
}

// simWorld drops nodes into a scene with physics on (so the magnet/shove
// behaviour actually moves bodies) and returns the engine ready to Simulate.
func simWorld(nodes ...engine.Node) *engine.Engine {
	eng := engine.NewEngine(800, 600)
	eng.Physics = &engine.PhysicsWorld{}

	scene := engine.NewScene()
	for _, n := range nodes {
		scene.AddChild(n)
	}

	eng.Scenes.Goto(scene)

	return eng
}

func allPickups(root engine.Node) []*Pickup {
	return core.Collect(core.Root(root), func(*Pickup) bool { return true })
}

// TestHeartMagnetizesAndHeals: a damaged player within magnetRadius pulls a
// heart in; once it closes to collectRadius the heart heals the player once
// and frees itself.
//
//nolint:paralleltest // shares Simulate's headless world
func TestHeartMagnetizesAndHeals(t *testing.T) {
	p := player.New()
	p.HP = p.Max - 10

	it := New(Heart)
	it.Transform().Position = engine.Vector2{X: magnetRadius - 5}

	eng := simWorld(p, it)

	for range 120 { // plenty of frames to close the gap at magnetSpeed
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, p.Max-10+heartHeal, p.HP, "the heart should heal the player exactly once")
	assert.Empty(t, allPickups(p), "the heart should be collected (freed) once it lands")
}

// TestFullHealthPlayerShovesHeart: a full-health player can't collect a heart
// (CanCollect gates it), so standing on it gets a light shove instead of
// magnetizing/vanishing.
func TestFullHealthPlayerShovesHeart(t *testing.T) { //nolint:paralleltest
	p := player.New() // full HP by default

	it := New(Heart)
	start := engine.Vector2{X: 5} // within playerShoveRadius
	it.Transform().Position = start

	eng := simWorld(p, it)

	for range 10 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, p.Max, p.HP, "a full-health player must not be healed")
	assert.NotEqual(
		t,
		start,
		it.Transform().Position,
		"the heart should be shoved away from a full-health player",
	)
	assert.Len(t, allPickups(p), 1, "an ineligible player must not collect it")
}

// TestCoinAlwaysCollectible: a coin has no CanCollect gate, so even a
// full-health player picks it up.
func TestCoinAlwaysCollectible(t *testing.T) { //nolint:paralleltest
	p := player.New() // full HP -- must not block a coin

	it := New(Coin)
	it.Transform().Position = engine.Vector2{X: magnetRadius - 5}

	eng := simWorld(p, it)

	for range 120 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Empty(t, allPickups(p), "a coin is always collectible")
}

// TestRockNeverCollected: Rock's CanCollect always refuses, however close or
// long the player stands on it -- it just keeps getting shoved.
func TestRockNeverCollected(t *testing.T) { //nolint:paralleltest
	p := player.New()
	p.HP = 1 // as needy as a player can be; must still make no difference

	it := New(Rock)
	it.Transform().Position = engine.Vector2{X: 5}

	eng := simWorld(p, it)

	for range 120 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Len(
		t,
		allPickups(p),
		1,
		"a Rock is never collectible, no matter how long the player stands on it",
	)
}

// TestPickupNeverSlowsPlayer locks in the "not solid to the player" rule: an
// item sitting right under a knocked-back player must not shave off any of
// that player's own velocity (Mask never includes LayerPlayer, so
// PhysicsWorld never resolves a player<->pickup pair at all). Compared
// against an identical player given the same knockback with no pickup nearby.
func TestPickupNeverSlowsPlayer(t *testing.T) { //nolint:paralleltest
	p := player.New()
	free := player.New()
	free.Transform().Position = engine.Vector2{X: 1000} // far from the pickup, the control

	blocker := New(Rock) // worst case: permanently uncollectible, sat right on the player
	blocker.Transform().Position = engine.Vector2{}

	kb := engine.Vector2{X: 300}
	p.TakeHit(core.Hit{Knockback: kb, Source: free}) // teammate source: shove only, no damage
	free.TakeHit(core.Hit{Knockback: kb, Source: p}) // identical shove, nothing nearby

	eng := simWorld(p, free, blocker)

	for range 30 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.InDelta(
		t,
		free.Transform().Position.X-1000,
		p.Transform().Position.X,
		1e-6,
		"a pickup under the player must not change its knockback trajectory",
	)
}

// TestPlayerMomentumShapesTheShove: a fast-moving (knocked-back) player must
// shove an ineligible item harder than a standing player does -- the push
// depends on the player's own speed, not a uniform pop regardless of motion.
func TestPlayerMomentumShapesTheShove(t *testing.T) { //nolint:paralleltest
	stillPlayer := player.New()
	still := New(Rock)
	still.Transform().Position = engine.Vector2{X: 5} // within playerShoveRadius

	fastPlayer := player.New()
	fastPlayer.Transform().Position = engine.Vector2{X: 1000} // its own isolated world
	fast := New(Rock)
	fast.Transform().Position = fastPlayer.Transform().Position.Add(engine.Vector2{X: 5})

	// A strong, persistent shove via knockback (kbVel), not a direct Velocity
	// assignment -- the FSM overwrites Velocity from kbVel every tick, so only
	// this survives across frames.
	fastPlayer.TakeHit(core.Hit{Knockback: engine.Vector2{X: 900}, Source: stillPlayer})

	eng := simWorld(stillPlayer, still, fastPlayer, fast)

	// A single tick: player nodes are added before their own item, so each
	// item reads its player's freshly-updated (post-knockback) Velocity this
	// same frame. Running more frames would let the fast player outrun its
	// item and leave shove range, understating the effect this test checks.
	eng.Simulate(1.0 / 60.0)

	assert.Greater(
		t,
		fast.Velocity.Length(),
		still.Velocity.Length(),
		"a fast-moving player should shove an item harder than a standing one",
	)
}

// TestPickupsShoveApartNotBlocked: two pickups spawned on top of each other
// must drift apart over time (the shove) rather than staying glued together
// or being teleported apart by a physics collision (Mask has no LayerPickup,
// so PhysicsWorld never resolves a pickup<->pickup pair).
func TestPickupsShoveApartNotBlocked(t *testing.T) { //nolint:paralleltest
	a := New(Rock)
	b := New(Rock)
	b.Transform().Position = engine.Vector2{
		X: 1,
	} // deeply overlapping, not literally the same point
	start := b.Transform().Position.Sub(a.Transform().Position).Length()

	eng := simWorld(a, b)

	for range 30 {
		eng.Simulate(1.0 / 60.0)
	}

	dist := a.Transform().Position.Sub(b.Transform().Position).Length()
	assert.Greater(t, dist, start, "two overlapping pickups should drift apart")
}

// TestBrushingAnotherItemOnlyDampensMomentum: an item already coasting with a
// strong residual velocity (e.g. fresh off a player's shove or a drop's pop)
// that grazes another pickup along its path must only slow down a little, not
// have its momentum replaced outright by the much weaker item-item push.
func TestBrushingAnotherItemOnlyDampensMomentum(t *testing.T) { //nolint:paralleltest
	moving := New(Rock)
	moving.Velocity = engine.Vector2{X: 300} // a strong residual impulse

	other := New(Rock)
	other.Transform().Position = engine.Vector2{X: 10} // within itemShoveRadius

	eng := simWorld(moving, other)

	eng.Simulate(1.0 / 60.0) // one frame: just the blend, not full convergence

	// A snap-to-push (the old, buggy behaviour) would leave Velocity.X near the
	// small outward item-item nudge (tens, not hundreds); the fix must instead
	// retain most of the original 300, only shaved down by the blend.
	assert.Greater(
		t,
		moving.Velocity.X,
		200.0,
		"a brush with another item should only dampen, not replace, existing momentum",
	)
}

// TestSetLifeExpires: a pickup given a lifetime (debug-spawned only; a normal
// Drop leaves it at zero, persistent) frees itself once the countdown runs
// out -- capping how many debug items a test session can pile up (each synced
// entity rides in the server's one-datagram-per-tick broadcast, so an
// unbounded pile eventually overflows it).
func TestSetLifeExpires(t *testing.T) { //nolint:paralleltest
	scene := engine.NewScene()

	it := New(Rock)
	it.SetLife(0.05)
	scene.AddChild(it)

	eng := engine.NewEngine(800, 600)
	eng.Scenes.Goto(scene)

	eng.Simulate(0.03) // under the countdown: still alive
	assert.Len(t, allPickups(scene), 1, "must not free before its lifetime elapses")

	eng.Simulate(0.03) // now past it
	assert.Empty(t, allPickups(scene), "must free itself once its lifetime elapses")
}

// TestDropBounds: Drop never spawns more than maxDrops, and every dropped item
// carries an outward impulse.
func TestDropBounds(t *testing.T) {
	t.Parallel()

	scene := engine.NewScene()
	eng := engine.NewEngine(800, 600)
	eng.Scenes.Goto(scene)

	Drop(scene, engine.Vector2{})
	eng.Simulate(1.0 / 60.0) // flush the queued adds

	dropped := allPickups(scene)
	assert.LessOrEqual(t, len(dropped), maxDrops)

	for _, it := range dropped {
		assert.NotZero(t, it.Velocity, "a drop should pop outward")
	}
}

// TestCapperTrimsOldestBeyondMax: with more pickups than the cap, the Capper
// frees the oldest (lowest NetworkID, spawned first) and keeps exactly Max --
// the newest ones.
func TestCapperTrimsOldestBeyondMax(t *testing.T) { //nolint:paralleltest
	const (
		total = 6
		keep  = 3
	)

	// Spawned in order: New() assigns monotonic ids, so items[0] is the oldest.
	// Track the ids we expect to survive (the last `keep`).
	items := make([]engine.Node, 0, total)
	survivors := make([]engine.NodeID, 0, keep)

	for i := range total {
		it := New(Rock)
		items = append(items, it)

		if i >= total-keep {
			survivors = append(survivors, it.NetworkID())
		}
	}

	eng := simWorld(append(items, NewCapper(keep))...)
	eng.Simulate(1.0 / 60.0) // one tick: Capper trims, QueueFree sweeps
	eng.Simulate(1.0 / 60.0) // freed nodes leave the tree on the next sweep

	left := allPickups(eng.Scenes.Root)
	assert.Len(t, left, keep, "capper keeps exactly Max pickups")

	leftIDs := make([]engine.NodeID, 0, len(left))
	for _, it := range left {
		leftIDs = append(leftIDs, it.NetworkID())
	}

	assert.ElementsMatch(t, survivors, leftIDs, "the newest pickups survive, oldest are freed")
}

// TestRemoteSquashFollowsPositionDelta: a co-op client's remote pickup has no
// RigidBody.Velocity of its own (ApplyNetworkSnapshot only ever writes
// Position), so its squash must instead react to the interpolated position
// actually moving frame-to-frame -- and settle back once it stops moving.
func TestRemoteSquashFollowsPositionDelta(t *testing.T) {
	t.Parallel()

	it := New(Coin)
	it.SetRemote()

	const dt = 1.0 / 60.0

	it.Update(dt) // first frame just establishes prevPos, no delta yet
	assert.Zero(t, it.squash, "no movement observed yet")

	for range 5 { // interpolator "moves" it a fixed step each frame
		it.Transform().Position = it.Transform().Position.Add(engine.Vector2{X: magnetSpeed * dt})
		it.Update(dt)
	}

	assert.NotZero(t, it.squash, "stretch should follow the position delta while it's moving")

	for range 60 { // position stops changing -- squash must relax back out
		it.Update(dt)
	}

	assert.InDelta(t, 0, it.squash, 1e-3, "squash should settle once the remote copy stops moving")
}
