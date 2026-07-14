package enemy

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
	"osen/examples/roguelike/internal/player"
)

// TestProjectileMissesFarFromPlayer: the player's hurtbox IS the physical
// footprint -- one square of floor, no directional bias -- so a shot passing
// nowhere near it just misses, from any direction. XY reach is never hacked per
// attack: flat, top-down distance is the only thing that decides a hit.
func TestProjectileMissesFarFromPlayer(t *testing.T) { //nolint:paralleltest
	eng := engine.NewEngine(1024, 768)
	scene := engine.NewScene()

	p := player.New()
	scene.AddChild(p)

	shot := newProjectile(engine.Vector2{Y: 100}, engine.Vector2{}) // stationary, well south
	scene.AddChild(shot)

	eng.Scenes.Goto(scene)

	for range 5 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, player.DefaultStats.MaxHP, p.HP, "a shot far from the player must not land")
}

// TestProjectileHitsNearFeet: a shot passing over the floor next to the player
// lands, from any direction. This is the regression the ground-origin rule
// fixed: the shot's node tracks the FLOOR it flies over (shotLift only lifts the
// sprite), so "near the feet in XY" is exactly what a hit looks like. The old
// version put the node up where the bullet was drawn, and every contact landed
// shotLift off to the north.
func TestProjectileHitsNearFeet(t *testing.T) { //nolint:paralleltest
	eng := engine.NewEngine(1024, 768)
	scene := engine.NewScene()

	p := player.New()
	scene.AddChild(p)

	shot := newProjectile(engine.Vector2{Y: 20}, engine.Vector2{}) // stationary, near the feet
	scene.AddChild(shot)

	eng.Scenes.Goto(scene)

	for range 5 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Less(t, p.HP, player.DefaultStats.MaxHP, "a shot near the feet must still land")
}
