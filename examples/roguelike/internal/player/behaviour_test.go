package player

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// TestMain runs the whole package headless, so New() builds players without
// touching ebiten (no GPU in CI). Tests that drive the engine sim therefore
// can't be parallel; the pure-function tests still opt in via t.Parallel.
func TestMain(m *testing.M) {
	core.Headless = true

	os.Exit(m.Run())
}

// simWorld drops nodes into a scene with physics on (so knockback/shoves
// actually move bodies) and returns the engine ready to Simulate.
func simWorld(t *testing.T, nodes ...engine.Node) *engine.Engine {
	t.Helper()

	eng := engine.NewEngine(800, 600)
	eng.Physics = &engine.PhysicsWorld{}

	scene := engine.NewScene()
	for _, n := range nodes {
		scene.AddChild(n)
	}

	eng.Scenes.Goto(scene)

	return eng
}

func countHitboxes(n engine.Node) int {
	c := 0

	for _, ch := range n.Children() {
		if ch.Name() == "Hitbox" {
			c++
		}
	}

	return c
}

func TestFacingToDir(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		v    engine.Vector2
		want facing4
	}{
		{"right", engine.Vector2{X: 1}, faceRight},
		{"left", engine.Vector2{X: -1}, faceLeft},
		{"down", engine.Vector2{Y: 1}, faceDown},
		{"up", engine.Vector2{Y: -1}, faceUp},
		// |X| >= |Y| ties go horizontal.
		{"diag down-right ties to right", engine.Vector2{X: 1, Y: 1}, faceRight},
		{"diag up-left ties to left", engine.Vector2{X: -1, Y: -1}, faceLeft},
		// Y dominates only when strictly larger.
		{"mostly up", engine.Vector2{X: 0.3, Y: -1}, faceUp},
	}

	for _, c := range cases {
		assert.Equal(t, c.want, facingToDir(c.v), c.name)
	}
}

func TestCardinalUnit(t *testing.T) {
	t.Parallel()

	// A diagonal aim snaps to the unit vector of its dominant axis -- never a
	// diagonal, so the swing lines up with the 4-direction art.
	assert.Equal(t, engine.Vector2{X: 1}, cardinalUnit(engine.Vector2{X: 2, Y: 1}))
	assert.Equal(t, engine.Vector2{X: -1}, cardinalUnit(engine.Vector2{X: -3, Y: 2}))
	assert.Equal(t, engine.Vector2{Y: -1}, cardinalUnit(engine.Vector2{X: 0.2, Y: -1}))
	assert.Equal(t, engine.Vector2{Y: 1}, cardinalUnit(engine.Vector2{X: 0.2, Y: 1}))

	// Output is always unit length.
	assert.InDelta(t, 1.0, cardinalUnit(engine.Vector2{X: 5, Y: 1}).Length(), 1e-9)
}

func TestTakeHitDamageAndKnockback(t *testing.T) { //nolint:paralleltest
	p := New()
	hp := p.HP

	p.TakeHit(core.Hit{Damage: 4, Knockback: engine.Vector2{X: 100}})

	assert.Equal(t, hp-4, p.HP, "damage applied")
	assert.Equal(t, engine.Vector2{X: 100}, p.kbVel, "knockback stored (mass 1)")
}

func TestRevive(t *testing.T) { //nolint:paralleltest
	p := New()
	p.TakeHit(core.Hit{Damage: p.HP}) // kill
	require.True(t, p.IsDead())

	p.Revive()

	assert.False(t, p.IsDead(), "alive again")
	assert.Equal(t, p.Max, p.HP, "full health")
}

func TestTakeHitIFrames(t *testing.T) { //nolint:paralleltest
	p := New()
	require.Positive(t, p.Stats.IFrames)

	p.TakeHit(core.Hit{Damage: 4, Knockback: engine.Vector2{X: 100}})
	hp := p.HP

	// Second hit while i-frames are open: no damage, knockback not refreshed.
	p.TakeHit(core.Hit{Damage: 4, Knockback: engine.Vector2{X: 999}})

	assert.Equal(t, hp, p.HP, "i-frames block the second hit")
	assert.Equal(t, engine.Vector2{X: 100}, p.kbVel, "knockback not re-applied during i-frames")
}

func TestMassResistsKnockback(t *testing.T) { //nolint:paralleltest
	p := New()
	p.Stats.Mass = 2 // twice as sturdy: half the knockback

	p.TakeHit(core.Hit{Damage: 1, Knockback: engine.Vector2{X: 100}})
	assert.Equal(t, engine.Vector2{X: 50}, p.kbVel, "TakeHit divides impulse by mass")

	p.ClearInvuln()
	p.TakeHit(core.Hit{Knockback: engine.Vector2{X: 100}, Source: New()}) // teammate
	assert.Equal(t, engine.Vector2{X: 50}, p.kbVel, "a friendly hit divides impulse by mass")
}

// TestFriendlyHitNoDamage covers the co-op rule inside TakeHit: a hit whose
// Source is another player only shoves -- no damage, no i-frames.
func TestFriendlyHitNoDamage(t *testing.T) { //nolint:paralleltest
	p := New()
	hp := p.HP

	landed := p.TakeHit(core.Hit{Damage: 99, Knockback: engine.Vector2{X: 80}, Source: New()})

	assert.True(t, landed, "a friendly hit still lands (as a shove)")
	assert.Equal(t, hp, p.HP, "a teammate's hit deals no damage")
	assert.Equal(t, engine.Vector2{X: 80}, p.kbVel)
}

func TestDeathBecomesGhost(t *testing.T) { //nolint:paralleltest
	p := New()
	eng := simWorld(t, p)

	p.TakeHit(core.Hit{Damage: p.HP, Knockback: engine.Vector2{X: 500}}) // lethal

	for range 3 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.True(t, p.IsDead())
	assert.Zero(t, p.Layer(), "a ghost is untargetable")
	assert.Equal(t, core.LayerWall|core.LayerDoor, p.Mask(),
		"a ghost collides with walls and can take doors")
	assert.Equal(t, engine.Vector2{}, p.kbVel, "death zeroes the knockback slide")
	assert.Equal(t, engine.Vector2{}, p.Velocity, "a ghost with no input stays put")
}

func TestGhostMovesAtGhostSpeed(t *testing.T) { //nolint:paralleltest
	require.NotEqual(t, DefaultStats.Speed, float64(GhostSpeed),
		"ghost has its own speed, not the living one")

	p := New()
	p.SetInput(func() (engine.Vector2, bool, uint64) {
		return engine.Vector2{X: 1}, false, 0 // hold right
	})
	eng := simWorld(t, p)

	p.TakeHit(core.Hit{Damage: p.HP}) // die -> ghost

	for range 2 { // tick 1 transitions into the ghost, tick 2 it moves
		eng.Simulate(1.0 / 60.0)
	}

	require.True(t, p.IsDead())
	assert.Equal(t, engine.Vector2{X: GhostSpeed}, p.Velocity,
		"the ghost free-roams at GhostSpeed, independent of Stats")
}

func TestEnterGhostThenReviveRestoresControl(t *testing.T) { //nolint:paralleltest
	p := New()
	p.EnterGhost() // mid-run joiner: ghost without a real death

	assert.True(t, p.IsDead(), "a fresh joiner enters as a ghost")
	assert.Equal(t, float64(GhostSpeed), p.MoveSpeed())

	p.Revive()

	assert.False(t, p.IsDead(), "the city return revives the ghost")
	assert.Equal(t, p.Stats.Speed, p.MoveSpeed(), "back to living speed")
}

func TestGhostMaskTakesDoors(t *testing.T) {
	t.Parallel()

	p := New()
	assert.Equal(t, core.LayerWall, p.Mask(), "alive: collides with walls only")

	p.EnterGhost()
	assert.Equal(t, core.LayerWall|core.LayerDoor, p.Mask(),
		"a ghost adds doors so it can follow the living between rooms")
	assert.Zero(t, p.Layer(), "but it stays untargetable")
}

// A corpse drops only for a player who actually lived and died here -- not for a
// mid-run joiner that spawned straight into the ghost. wasAlive is the gate.
func TestJoinGhostNeverConfirmedAlive(t *testing.T) { //nolint:paralleltest
	// Server / single-player path: the joiner is ghosted before its alive state
	// ever ticks.
	join := New()
	join.EnterGhost()
	assert.False(t, join.wasAlive, "a join-ghost never lived -> no corpse")

	lived := New()
	eng := simWorld(t, lived)
	eng.Simulate(1.0 / 60.0) // one alive tick
	assert.True(t, lived.wasAlive, "a player that lived a tick drops a corpse on death")
}

func TestClientJoinGhostNeverConfirmedAlive(t *testing.T) {
	t.Parallel()

	// Client path: liveness comes from synced health, never the (un-ticked) FSM.
	joiner := NewNet(true)
	joiner.ApplyNetHealth(0, false) // first sync is already dead (joined mid-run)
	assert.True(t, joiner.IsDead())
	assert.False(t, joiner.wasAlive, "never seen alive on the client -> no corpse")

	teammate := NewNet(false)
	teammate.ApplyNetHealth(5, false) // seen alive...
	teammate.ApplyNetHealth(0, false) // ...then died
	assert.True(t, teammate.wasAlive, "seen alive then dead -> corpse drops")
}

func TestAttackSpawnsHitboxInFacing(t *testing.T) { //nolint:paralleltest
	p := New()
	p.facing = engine.Vector2{X: 1} // face right
	eng := simWorld(t, p)

	p.attack()
	eng.Simulate(1.0 / 60.0) // flush the QueueAddChild

	require.Equal(t, 1, countHitboxes(p))

	var hb engine.Node

	for _, ch := range p.Children() {
		if ch.Name() == "Hitbox" {
			hb = ch
		}
	}

	// The swing reaches out along the facing (right => +X) as a FLAT top-down
	// offset from the player's ground origin. No chest fudge in Y: height is
	// core.Elevation's job now, and it's what lifts the box on screen instead.
	pos := hb.Transform().Position
	assert.Positive(t, pos.X, "swing spawns ahead in the facing direction")
	assert.Zero(t, pos.Y, "swing spawns on the ground plane, not at a faked-up chest Y")
}

func TestAttackRespectsCooldown(t *testing.T) { //nolint:paralleltest
	p := New()
	p.SetInput(func() (engine.Vector2, bool, uint64) {
		return engine.Vector2{}, true, 0 // hold attack every tick
	})

	eng := simWorld(t, p)

	// Over a window shorter than one cooldown only the first frame swings.
	frames := 5
	require.Less(t, float64(frames)/60.0, p.Stats.AttackCD)

	for range frames {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, 1, countHitboxes(p), "cooldown gates repeated swings")
}

func TestSnapshotRoundTrip(t *testing.T) { //nolint:paralleltest
	src := New()
	src.Transform().Position = engine.Vector2{X: 42, Y: -7}
	src.facing = engine.Vector2{X: -1}
	src.TakeHit(
		core.Hit{Damage: 5, Knockback: engine.Vector2{X: 300}},
	) // sets hp, kbVel (so the kb flag trips)

	// e.g. a live /stats set on the server -- MaxHP and Max always move together
	// (mirroring the /stats command's own maxhp setter).
	src.Stats = Stats{
		MaxHP: 20, Speed: 300, IFrames: 2, AttackDamage: 9,
		AttackReach: 40, AttackCD: 0.1, HitKnockback: 700, Mass: 3,
	}
	src.Max = src.Stats.MaxHP

	snap := src.NetworkSnapshot()

	dst := NewNet(false) // a remote teammate copy
	dst.ApplyNetworkSnapshot(snap)

	assert.Equal(t, src.Transform().Position, dst.Transform().Position)
	assert.Equal(t, src.facing, dst.facing)
	assert.Equal(t, src.HP, dst.HP)
	assert.Equal(t, src.Max, dst.Max, "maxhp reaches the HUD's heart count")
	assert.Equal(t, src.Stats, dst.Stats, "the whole Stats profile crosses the wire")
	assert.Equal(t, src.Username(), snap.Strings["name"])
	assert.InDelta(t, 1.0, snap.Extra["kb"], 1e-9, "knockback flag set while sliding")
}

func TestApplyNetHealth(t *testing.T) { //nolint:paralleltest
	p := NewNet(false)

	p.ApplyNetHealth(7, true)
	assert.Equal(t, 7, p.HP)
	assert.True(t, p.Invulnerable(), "invuln=true arms the blink window")

	p.ApplyNetHealth(7, false)
	assert.False(t, p.Invulnerable(), "invuln=false clears it")
}

func TestApplyNetStats(t *testing.T) { //nolint:paralleltest
	p := NewNet(true) // the local player: prediction reads Stats.Speed off this copy

	stats := Stats{
		MaxHP: 20, Speed: 300, IFrames: 2, AttackDamage: 9,
		AttackReach: 40, AttackCD: 0.1, HitKnockback: 700, Mass: 3,
	}
	p.ApplyNetStats(stats)

	assert.Equal(t, stats, p.Stats, "the whole profile lands, not just maxhp/speed")
	assert.Equal(t, 20, p.Max, "HUD heart count follows a live /stats set maxhp")
}

func TestClientApplySwingEdgeDetect(t *testing.T) { //nolint:paralleltest
	p := NewNet(true)
	eng := simWorld(t, p)

	// atk still 0: no swing has happened.
	p.ClientApplySwing(0, engine.Vector2{X: 1})
	eng.Simulate(1.0 / 60.0)
	assert.Equal(t, 0, countHitboxes(p), "atk==0 spawns nothing")

	// First real counter value spawns one visual swing and adopts its facing.
	p.ClientApplySwing(1, engine.Vector2{X: -1})
	eng.Simulate(1.0 / 60.0)
	assert.Equal(t, engine.Vector2{X: -1}, p.facing)
	assert.Equal(t, 1, countHitboxes(p))

	// Same counter again (a repeated snapshot) must not re-swing.
	p.ClientApplySwing(1, engine.Vector2{X: -1})
	eng.Simulate(1.0 / 60.0)
	assert.Equal(t, 1, countHitboxes(p), "repeated atk seq is ignored")
}

func TestEnterRoomResets(t *testing.T) { //nolint:paralleltest
	p := New()
	p.kbVel = engine.Vector2{X: 200}

	room := engine.InitNode(&engine.Group{})
	room.Transform().Position = engine.Vector2{X: 1000, Y: 500}

	p.EnterRoom(room, engine.Vector2{X: 10, Y: 20})

	assert.Equal(t, room, p.Room())
	assert.Equal(t, engine.Vector2{X: 1010, Y: 520}, p.Transform().Position, "placed at room+entry")
	assert.Equal(t, engine.Vector2{}, p.kbVel, "knockback cleared on transition")
	assert.False(t, p.CanUseDoor(), "door cooldown is open right after entering")
}

// TestGroundOrigin pins the ground-origin rule (core/elevation.go): the player's
// position IS their feet. No hidden body-centre offset anywhere in gameplay --
// that fudge is what made hitboxes and hurtboxes drift out of the top-down world
// in the first place.
func TestGroundOrigin(t *testing.T) {
	t.Parallel()

	p := New()
	p.Transform().Position = engine.Vector2{X: 100, Y: 200}

	// Center is a VIEW-only read (the camera frames it); nothing in gameplay
	// steers at it.
	assert.Equal(t, engine.Vector2{X: 100, Y: 200 - spriteH/2}, p.Center())
}

// TestElevationNeverMovesTheFootprint is the levitation case, exercised before
// the buff exists: raising Z lifts the drawn body and the camera framing, and
// leaves the collision footprint exactly where it was. The floor is still the
// floor.
func TestElevationNeverMovesTheFootprint(t *testing.T) {
	t.Parallel()

	p := New()
	p.Transform().Position = engine.Vector2{X: 100, Y: 200}
	p.Z = 60

	assert.Equal(t, engine.Vector2{X: 100, Y: 200}, p.Transform().Position,
		"elevation must never move the body's ground footprint")
	assert.Equal(t, engine.Vector2{X: 100, Y: 200 - spriteH/2 - 60}, p.Center(),
		"the camera frames the body where it is drawn")
}
