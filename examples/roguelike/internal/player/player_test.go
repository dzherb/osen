package player

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// TestHitboxShovesPlayerNoDamage covers the co-op PvP rule: a player's swing
// knocks another player back (position moves) but deals no damage, and never
// hits its own wielder.
// Not parallel: it toggles the Headless global, so it must run alone.
func TestHitboxShovesPlayerNoDamage(t *testing.T) { //nolint:paralleltest
	core.Headless = true // build players without ebiten sprites

	defer func() { core.Headless = false }()

	eng := engine.NewEngine(1024, 768)
	eng.Physics = &engine.PhysicsWorld{} // so the shove actually moves the body

	scene := engine.NewScene()

	attacker := New()
	attacker.Transform().Position = engine.Vector2{X: 100, Y: 100}

	victim := New()
	victim.Transform().Position = engine.Vector2{X: 100, Y: 100}

	scene.AddChild(attacker)
	scene.AddChild(victim)

	kb := engine.Vector2{X: DefaultStats.HitKnockback}
	hb := core.NewHitbox(DefaultStats.AttackDamage, kb, attacker, true)
	hb.Transform().Position = engine.Vector2{X: 100, Y: 100} // over both players
	scene.AddChild(hb)

	eng.Scenes.Goto(scene)

	for range 3 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, DefaultStats.MaxHP, victim.HP, "a teammate's swing must not damage")
	assert.Greater(t, victim.Transform().Position.X, 100.0, "the swing should shove the victim")

	assert.Equal(t, DefaultStats.MaxHP, attacker.HP, "the swing must not hit its wielder")
	assert.Equal(t, engine.Vector2{X: 100, Y: 100}, attacker.Transform().Position)
}
