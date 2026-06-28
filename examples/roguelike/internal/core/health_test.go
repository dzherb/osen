package core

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
func (d *dummy) Layer() uint32       { return LayerEnemy }
func (d *dummy) Mask() uint32        { return 0 }

func (d *dummy) TakeHit(_ int, kb engine.Vector2) {
	d.hits++
	d.lastKB = kb
}

func TestResist(t *testing.T) {
	t.Parallel()

	impulse := engine.Vector2{X: 100, Y: 0}

	// mass 1 = unchanged; mass 2 = halved; mass <= 0 = unchanged (div-by-zero guard).
	assert.Equal(t, impulse, Resist(impulse, 1))
	assert.Equal(t, engine.Vector2{X: 50}, Resist(impulse, 2))
	assert.Equal(t, impulse, Resist(impulse, 0))
	assert.Equal(t, impulse, Resist(impulse, -3))
}

func TestHealthIFrames(t *testing.T) {
	t.Parallel()

	h := NewHealth(10)

	assert.True(t, h.Hurt(3, 0.5))
	assert.Equal(t, 7, h.HP)

	assert.False(t, h.Hurt(3, 0.5), "second hit inside i-frames must not land")
	assert.Equal(t, 7, h.HP)

	h.TickInvuln(0.6) // i-frames expire

	assert.True(t, h.Hurt(3, 0.5))
	assert.Equal(t, 4, h.HP)
}

// TestHitboxDamagesOnce drives a real headless Simulate: a Hitbox overlapping a
// target must apply damage exactly once (JustEntered fires only on overlap
// start), even across several frames while the swing is still alive.
func TestHitboxDamagesOnce(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(1024, 768)

	scene := engine.NewScene()

	target := engine.InitNode(&dummy{})
	scene.AddChild(target)

	hb := NewHitbox(3, engine.Vector2{X: 10}, nil, true)
	scene.AddChild(hb) // overlaps target at the origin

	eng.Scenes.Goto(scene)

	for range 5 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, 1, target.hits, "one swing should hit a target once")
	assert.Equal(t, engine.Vector2{X: 10}, target.lastKB)
}
