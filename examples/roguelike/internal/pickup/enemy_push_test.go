package pickup_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
	"osen/examples/roguelike/internal/enemy"
	"osen/examples/roguelike/internal/pickup"
)

// TestEnemyShovesPickup: an enemy is never a collector (only players collect),
// but it's still a shover -- standing on an item shoves it, same as a player
// (see pickup.go's shoverPush). The enemy's own AI (wander) picks a random
// heading, so its position is pinned every tick to keep it reliably on top of
// the item.
//
// This lives in its own external (_test package) file rather than alongside
// the rest of pickup's tests: pickup_test.go is an internal (white-box) test,
// same package as pickup itself, and enemy's own code already imports pickup
// (for Drop) -- an internal test file also importing enemy would be a real
// import cycle for the test binary. A black-box test is a separate package,
// so it isn't.
func TestEnemyShovesPickup(t *testing.T) { //nolint:paralleltest
	e := enemy.NewChaser() // the shove doesn't care which kind

	it := pickup.New(pickup.Coin)
	start := engine.Vector2{X: 5} // well within the shove radius
	it.Transform().Position = start

	eng := engine.NewEngine(800, 600)
	eng.Physics = &engine.PhysicsWorld{}

	scene := engine.NewScene()
	scene.AddChild(e)
	scene.AddChild(it)
	eng.Scenes.Goto(scene)

	for range 10 {
		e.Transform().Position = engine.Vector2{} // pin it; wander is random

		eng.Simulate(1.0 / 60.0)
	}

	assert.NotEqual(t, start, it.Transform().Position,
		"the coin should be shoved away from an enemy standing on it")
	assert.False(t, it.IsQueuedForFree(), "an enemy must never collect a pickup")
}
