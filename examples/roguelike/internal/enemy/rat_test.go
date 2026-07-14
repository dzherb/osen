package enemy

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// TestMain runs the whole package headless (like the player package), so New()
// builds enemies without an ebiten graphics context. ratChase/ratRun's
// stamina/speed logic never touches the sprite; the animation side is
// exercised by the roguelike example run instead (see CLAUDE.md).
func TestMain(m *testing.M) {
	core.Headless = true

	os.Exit(m.Run())
}

// sameRoomRat parents a fresh Rat and Player under a common scene (so
// nearestPlayerInRoom can find the player) and tags them into the same room.
func sameRoomRat(t *testing.T, playerDist float64) *Enemy {
	t.Helper()

	scene := engine.NewScene()

	rat := New(Rat)
	scene.AddChild(rat)
	rat.SetRoom(scene)

	p := player.New()
	p.Transform().Position = engine.Vector2{X: playerDist}
	scene.AddChild(p)
	p.SetRoom(scene)

	return rat
}

// Not parallel: TestMain flips the package-wide core.Headless flag.
func TestRatChaseEntersRunWhenCloseWithStamina(t *testing.T) { //nolint:paralleltest
	rat := sameRoomRat(t, ratRunRange-50) // well inside burst range
	rat.fsm.Start(rat, stateRatChase)

	rat.Update(1.0 / 60.0) // this tick still walks; the switch takes effect next tick
	assert.Equal(
		t,
		stateRatRun,
		rat.fsm.Current(),
		"close with fuel in the tank should duck into the run state",
	)

	rat.Update(1.0 / 60.0)
	assert.InDelta(t, ratRunSpeed, rat.Velocity.Length(), 1.0, "the run state should burst")
	assert.Less(t, ratViewOf(rat).stamina, ratStaminaMax, "bursting must drain stamina")
}

// TestRatChaseSteersOnTheGroundPlane: a rat level with the player (same Y) must
// steer straight across. Regression guard for the whole ground-origin rule --
// steering reads the target's floor position, so nobody can quietly reintroduce
// a "chest" offset in Y, which would tilt every chase off-axis.
func TestRatChaseSteersOnTheGroundPlane(t *testing.T) { //nolint:paralleltest
	rat := sameRoomRat(t, ratRunRange+500) // far enough to stay in ratChase, not ratRun
	rat.fsm.Start(rat, stateRatChase)

	rat.Update(1.0 / 60.0)

	assert.InDelta(t, 0, rat.Velocity.Y, 1e-6,
		"level with the player's feet, a rat aiming at the chest would steer off-axis")
}

func TestRatChaseWalksWhenFar(t *testing.T) { //nolint:paralleltest
	rat := sameRoomRat(t, ratRunRange+500) // well outside burst range
	ratViewOf(rat).stamina = 0.5
	rat.fsm.Start(rat, stateRatChase)

	rat.Update(1.0 / 60.0)

	assert.Equal(
		t,
		stateRatChase,
		rat.fsm.Current(),
		"far from the player, the rat should keep walking",
	)
	assert.InDelta(t, rat.Stats.Speed, rat.Velocity.Length(), 1.0,
		"far from the player, the rat should just walk toward it")
	assert.Greater(t, ratViewOf(rat).stamina, 0.5, "walking must regenerate stamina")
}

func TestRatChaseWithholdsBurstBelowStaminaMin(t *testing.T) { //nolint:paralleltest
	// Regression: right after a burst drains to 0, a single regen tick nudges
	// stamina barely above 0. Without a real minimum, close range would
	// re-trigger the burst immediately, flapping ratChase/ratRun every frame.
	rat := sameRoomRat(t, ratRunRange-50) // close enough range-wise
	ratViewOf(rat).stamina = ratStaminaMin - 0.01
	rat.fsm.Start(rat, stateRatChase)

	rat.Update(1.0 / 60.0)

	assert.Equal(t, stateRatChase, rat.fsm.Current(),
		"a tank below the minimum must not re-trigger a burst even at close range")
}

func TestRatChaseBurstsOnceStaminaMinReached(t *testing.T) { //nolint:paralleltest
	rat := sameRoomRat(t, ratRunRange-50)
	ratViewOf(rat).stamina = ratStaminaMin
	rat.fsm.Start(rat, stateRatChase)

	rat.Update(1.0 / 60.0)

	assert.Equal(
		t,
		stateRatRun,
		rat.fsm.Current(),
		"reaching the minimum should allow another burst",
	)
}

func TestRatRunContinuesOutOfRangeUntilStaminaEmpty(t *testing.T) { //nolint:paralleltest
	// The burst already started (fsm forced into stateRatRun); the player is
	// now out of ratRunRange, but the burst must not cut out just because of
	// that -- only an empty tank (or losing the target) should end it.
	rat := sameRoomRat(t, ratRunRange+500)
	ratViewOf(rat).stamina = 0.5
	rat.fsm.Start(rat, stateRatRun)

	rat.Update(1.0 / 60.0)

	assert.Equal(
		t,
		stateRatRun,
		rat.fsm.Current(),
		"a burst must not cut out just from losing range",
	)
	assert.InDelta(t, ratRunSpeed, rat.Velocity.Length(), 1.0, "it should keep bursting")
	assert.Less(t, ratViewOf(rat).stamina, 0.5, "bursting must drain stamina")
}

func TestRatRunStopsWhenStaminaEmpty(t *testing.T) { //nolint:paralleltest
	rat := sameRoomRat(t, ratRunRange-50) // still close enough that range isn't why it stops
	ratViewOf(rat).stamina = 0.001
	rat.fsm.Start(rat, stateRatRun)

	rat.Update(1.0 / 60.0)
	assert.Equal(t, stateRatChase, rat.fsm.Current(), "an empty tank must end the burst")

	rat.Update(1.0 / 60.0)
	assert.InDelta(t, rat.Stats.Speed, rat.Velocity.Length(), 1.0, "it should fall back to walking")
}

func TestRatStaminaClampsToMax(t *testing.T) { //nolint:paralleltest
	rat := sameRoomRat(t, ratRunRange+500)
	ratViewOf(rat).stamina = ratStaminaMax
	rat.fsm.Start(rat, stateRatChase)

	rat.Update(1.0 / 60.0)

	assert.LessOrEqual(t, ratViewOf(rat).stamina, ratStaminaMax, "stamina must not exceed the tank")
}

// TestRatContactReachesPlayerFromSouth pins down that contactRange (see
// enemy.go) is still enough for a close melee attacker to connect: physical
// push-out settles a chasing rat just outside the player's hurtbox (which
// matches the physical footprint exactly, no margin), and the bite radius
// must close that remaining gap on its own.
func TestRatContactReachesPlayerFromSouth(t *testing.T) { //nolint:paralleltest
	eng := engine.NewEngine(1024, 768)
	eng.Physics = &engine.PhysicsWorld{} // push-out settles the rat against the player

	scene := engine.NewScene()

	p := player.New()
	scene.AddChild(p)
	p.SetRoom(scene)

	rat := New(Rat)
	rat.Transform().Position = engine.Vector2{Y: 200} // south of the player
	scene.AddChild(rat)
	rat.SetRoom(scene)
	rat.fsm.Start(rat, stateRatChase) // aggressive: contact damage is armed

	eng.Scenes.Goto(scene)

	for range 60 { // long enough to close the distance and land a bite
		eng.Simulate(1.0 / 60.0)
	}

	assert.Less(t, p.HP, player.DefaultStats.MaxHP,
		"a rat approaching from the south must still land its contact bite")
}

func TestRatRunViewStateIsSynced(t *testing.T) { //nolint:paralleltest
	rat := sameRoomRat(t, ratRunRange-50)
	rat.fsm.Start(rat, stateRatRun)

	assert.Equal(t, viewRunning, rat.viewState(),
		"the burst must be its own wire-synced view bucket, not inferred from movement")
}
