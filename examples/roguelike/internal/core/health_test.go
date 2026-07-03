package core

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
)

// dummy is a minimal Hittable target: a Collidable on the enemy layer with no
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

func (d *dummy) TakeHit(hit Hit) bool {
	d.hits++
	d.lastKB = hit.Knockback

	return true
}

func TestResist(t *testing.T) {
	t.Parallel()

	impulse := engine.Vector2{X: 100, Y: 0}

	// mass 1 = unchanged; mass 2 = halved; mass <= 0 = unchanged (div-by-zero guard).
	assert.Equal(t, impulse, Resist(impulse, 1))
	assert.Equal(t, engine.Vector2{X: 50}, Resist(impulse, 2))
	assert.Equal(t, impulse, Resist(impulse, 0))
	assert.Equal(t, impulse, Resist(impulse, -3))

	// Magnitude is capped at MaxKnockback (anti-tunneling), direction preserved.
	big := engine.Vector2{X: 3 * MaxKnockback, Y: 0}
	assert.Equal(t, engine.Vector2{X: MaxKnockback}, Resist(big, 1))
	// Cap applies even through the mass <= 0 guard.
	assert.Equal(t, engine.Vector2{X: MaxKnockback}, Resist(big, 0))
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

func TestHealthHeal(t *testing.T) {
	t.Parallel()

	h := NewHealth(10)
	h.HP = 4

	assert.True(t, h.Heal(3))
	assert.Equal(t, 7, h.HP)

	assert.True(t, h.Heal(100), "heal still lands even if it overshoots Max")
	assert.Equal(t, 10, h.HP, "HP caps at Max")

	assert.False(t, h.Heal(1), "already full: no-op")
	assert.Equal(t, 10, h.HP)

	h.HP = 0 // dead
	assert.False(t, h.Heal(5), "a dead target can't be healed")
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

	hb := NewHitbox(HitboxParams{
		Hit:    Hit{Damage: 3, Knockback: engine.Vector2{X: 10}},
		Shape:  engine.RectShape{HalfWidth: 16, HalfHeight: 16},
		Mask:   LayerEnemy,
		Life:   swingTestLife,
		Server: true,
	})
	scene.AddChild(hb) // overlaps target at the origin

	eng.Scenes.Goto(scene)

	for range 5 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, 1, target.hits, "one transient swing should hit a target once")
	assert.Equal(t, engine.Vector2{X: 10}, target.lastKB)
}

const swingTestLife = 0.2 // long enough to outlive the 5-frame sweep above

// TestHitboxRadial: a radial hitbox ignores the input knockback's direction and
// pushes each target straight away from the box's centre, keeping the magnitude.
func TestHitboxRadial(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(1024, 768)
	scene := engine.NewScene()

	target := engine.InitNode(&dummy{})
	target.Transform().Position = engine.Vector2{Y: 10} // due "north" of the box
	scene.AddChild(target)

	hb := NewHitbox(HitboxParams{
		Hit: Hit{
			Knockback: engine.Vector2{X: 100},
		}, // input points +X; radial must override to +Y
		Shape:  engine.CircleShape{Radius: 20},
		Mask:   LayerEnemy,
		Radial: true,
		Server: true,
	})
	scene.AddChild(hb)
	eng.Scenes.Goto(scene)

	for range 3 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.InDelta(t, 0, target.lastKB.X, 1e-9, "radial kb drops the input X direction")
	assert.InDelta(
		t,
		100,
		target.lastKB.Y,
		1e-9,
		"radial kb points from box to target, magnitude kept",
	)
}

// TestHurtboxGate: a persistent hitbox re-hits every frame it overlaps a target,
// and a Hurtbox whose active gate goes false (the player i-frame trick) drops out
// of the collision world so no hit lands until it comes back.
func TestHurtboxGate(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(1024, 768)
	scene := engine.NewScene()

	blocked := false

	target := engine.InitNode(&dummy{})
	target.Transform().Position = engine.Vector2{
		X: 1000,
	} // far away: only its hurtbox overlaps the box
	scene.AddChild(target)

	hurt := NewHurtbox(
		target,
		engine.RectShape{HalfWidth: 8, HalfHeight: 8},
		LayerEnemy,
		func() bool { return !blocked },
	)
	scene.AddChild(hurt) // at the origin, over the hitbox

	hb := NewHitbox(HitboxParams{
		Hit:    Hit{Damage: 1},
		Shape:  engine.RectShape{HalfWidth: 16, HalfHeight: 16},
		Mask:   LayerEnemy,
		Life:   0, // persistent
		Server: true,
	})
	scene.AddChild(hb)
	eng.Scenes.Goto(scene)

	for range 3 {
		eng.Simulate(1.0 / 60.0)
	}

	got := target.hits
	assert.Positive(t, got, "a persistent hitbox re-hits while overlapping")

	blocked = true // "i-frames": the hurtbox leaves collision

	// One stale overlap from the previous sweep can still resolve (the engine's
	// one-frame collision lag); after that the gate holds, so hits plateau.
	for range 2 {
		eng.Simulate(1.0 / 60.0)
	}

	mid := target.hits

	for range 3 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Equal(t, mid, target.hits, "no hits land while the hurtbox is gated off")

	blocked = false

	for range 3 {
		eng.Simulate(1.0 / 60.0)
	}

	assert.Greater(t, target.hits, got, "hits resume once the hurtbox comes back")
}
