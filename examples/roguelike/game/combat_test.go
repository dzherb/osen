package game

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
)

// dummy is a minimal Damageable target: a Collidable on the enemy layer with no
// sprite/image, so the test stays headless (no ebiten graphics).
type dummy struct {
	engine.BaseNode
	engine.CollisionState

	hits   int
	lastKB engine.Vector2
}

func (d *dummy) Shape() engine.Shape { return engine.RectShape{HalfWidth: 8, HalfHeight: 8} }
func (d *dummy) Layer() uint32       { return layerEnemy }
func (d *dummy) Mask() uint32        { return 0 }

func (d *dummy) TakeHit(dmg int, kb engine.Vector2) {
	d.hits++
	d.lastKB = kb
}

func TestHealthIFrames(t *testing.T) {
	t.Parallel()

	h := NewHealth(10)

	assert.True(t, h.Hurt(3, 0.5))
	assert.Equal(t, 7, h.HP)

	assert.False(t, h.Hurt(3, 0.5), "second hit inside i-frames must not land")
	assert.Equal(t, 7, h.HP)

	h.tickInvuln(0.6) // i-frames expire

	assert.True(t, h.Hurt(3, 0.5))
	assert.Equal(t, 4, h.HP)
}

// TestHitboxDamagesOnce drives a real headless Simulate: a Hitbox overlapping a
// target must apply damage exactly once (JustEntered fires only on overlap
// start), even across several frames while the swing is still alive.
func TestHitboxDamagesOnce(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(RoomW, RoomH)

	scene := engine.NewScene()

	target := engine.InitNode(&dummy{})
	scene.AddChild(target)

	hb := NewHitbox(attackDamage, engine.Vector2{X: 10})
	scene.AddChild(hb) // overlaps target at the origin

	eng.Scenes.Goto(scene)

	for range 5 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, 1, target.hits, "one swing should hit a target once")
	assert.Equal(t, engine.Vector2{X: 10}, target.lastKB)
}

// TestHitboxShovesPlayerNoDamage covers the co-op PvP rule: a player's swing
// knocks another player back (position moves) but deals no damage, and never
// hits its own wielder.
// Not parallel: it toggles the Headless global, so it must run alone.
func TestHitboxShovesPlayerNoDamage(t *testing.T) { //nolint:paralleltest
	Headless = true // build players without ebiten sprites

	defer func() { Headless = false }()

	eng := engine.NewEngine(RoomW, RoomH)
	eng.Physics = &engine.PhysicsWorld{} // so the shove actually moves the body

	scene := engine.NewScene()

	attacker := NewPlayer()
	attacker.Transform().Position = engine.Vector2{X: 100, Y: 100}

	victim := NewPlayer()
	victim.Transform().Position = engine.Vector2{X: 100, Y: 100}

	scene.AddChild(attacker)
	scene.AddChild(victim)

	hb := NewHitbox(attackDamage, engine.Vector2{X: hitKnockback})
	hb.owner = attacker
	hb.Transform().Position = engine.Vector2{X: 100, Y: 100} // over both players
	scene.AddChild(hb)

	eng.Scenes.Goto(scene)

	for range 3 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, playerMaxHP, victim.HP, "a teammate's swing must not damage")
	assert.Greater(t, victim.Transform().Position.X, 100.0, "the swing should shove the victim")

	assert.Equal(t, playerMaxHP, attacker.HP, "the swing must not hit its wielder")
	assert.Equal(t, engine.Vector2{X: 100, Y: 100}, attacker.Transform().Position)
}
