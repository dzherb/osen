package game

import (
	"image/color"
	"math"
	"math/rand"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Enemy tuning.
const (
	enemyMaxHP    = 6
	enemySpeed    = 85
	enemyIFrames  = 0.05 // tiny; JustEntered already makes one swing hit once
	contactDamage = 1
	// contactRange must exceed the resting center distance of two touching
	// bodies (playerHalf+enemyHalf), since physics now keeps them from
	// overlapping -- otherwise the damage check could never fire.
	contactRange     = 28
	contactKnockback = 280 // beats playerSpeed briefly so a touch shoves the player
	enemySize        = 22

	// Separation steering: enemies veer away from neighbors within
	// separationRadius so they spread out and hold a small gap instead of
	// grinding into one pile at the player. Weight > 1 lets a very close
	// neighbor briefly override the chase toward the player.
	separationRadius = 42
	separationWeight = 1.5

	// Idle wandering (no live player): amble slowly, repicking a random
	// heading (sometimes a pause) every wanderInterval seconds.
	idleSpeed       = 40
	wanderInterval  = 1.3
	idlePauseChance = 0.35
)

// Enemy is a kinematic RigidBody that stops at walls and passes through other
// bodies. Its behavior is a small state machine (idle wander <-> chase) so it
// keeps moving even with no player around. ponytail: split into a game/enemy
// package once a second enemy type with different states lands.
type Enemy struct {
	engine.BaseNode
	engine.RigidBody
	engine.CollisionState
	Health

	fsm   Machine[*Enemy]
	kbVel engine.Vector2

	room        *Room          // which room this enemy belongs to (set at spawn)
	wanderDir   engine.Vector2 // current idle heading (zero = pausing)
	wanderTimer float64        // seconds until the next heading repick

	sprite *engine.Sprite // nil on a headless server; the view layer
	shown  State[*Enemy]  // which state's color is currently displayed
}

func NewEnemy() *Enemy {
	e := engine.InitNode(&Enemy{Health: NewHealth(enemyMaxHP)})

	e.sprite = engine.NewSprite(enemyStateImage(stateEnemyIdle))
	e.AddChild(e.sprite)

	e.fsm.Start(e, stateEnemyIdle)
	e.SetName("Enemy")

	return e
}

func (e *Enemy) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: enemySize / 2, HalfHeight: enemySize / 2}
}

// Layer/Mask drop to 0 once dead so the corpse leaves collision entirely --
// living bodies and swings pass straight through it.
func (e *Enemy) Layer() uint32 {
	if e.IsDead() {
		return 0
	}

	return layerEnemy
}

// Mask (alive): push out of walls, other enemies (no clumping), and players (so
// an enemy stops at the player's body instead of climbing to its center).
// Resolve splits the player/enemy push 50/50, which also shoves the player.
func (e *Enemy) Mask() uint32 {
	if e.IsDead() {
		return 0
	}

	return layerWall | layerEnemy | layerPlayer
}

// TakeHit satisfies Damageable: a player's swing lands here.
func (e *Enemy) TakeHit(dmg int, knockback engine.Vector2) {
	if !e.Hurt(dmg, enemyIFrames) {
		return
	}

	e.kbVel = knockback

	if parent := e.Parent(); parent != nil {
		spawnBlood(parent, e.Transform().Position, knockback)
	}
}

func (e *Enemy) Update(dt float64) {
	e.tickInvuln(dt)
	e.kbVel = e.kbVel.Scale(knockbackDecay)
	e.fsm.Tick(e, dt) // death is a state, not a despawn -- see enemyDead
	e.updateView()
}

// updateView is the render layer: it picks the enemy's color from the current
// gameplay state. It reads fsm.Current() and never lives inside a State, so the
// states stay pure logic -- and on a headless server (sprite == nil) it's a
// no-op. Swaps only when the state actually changes.
func (e *Enemy) updateView() {
	if e.sprite == nil || e.fsm.Current() == e.shown {
		return
	}

	e.shown = e.fsm.Current()
	e.sprite.Image = enemyStateImage(e.shown)
}

// steer drives the body toward dir (a unit heading, or zero to hold position) at
// speed, always blended with separation from nearby enemies and the current
// knockback impulse. Shared by both states so the movement rule lives once.
func (e *Enemy) steer(dir engine.Vector2, speed float64) {
	s := separation(e).Scale(separationWeight).Add(dir)
	e.Velocity = normalize(s).Scale(speed).Add(e.kbVel)
}

// Enemy states. Singletons: per-enemy data lives on the Enemy, not here.
var (
	stateEnemyIdle  State[*Enemy] = enemyIdle{}
	stateEnemyChase State[*Enemy] = enemyChase{}
	stateEnemyDead  State[*Enemy] = enemyDead{}
)

// Per-state colors + lazily built, shared sprite images (one per state, since
// every enemy is the same size/color). Lazy so the ebiten images are created at
// runtime, not package init.
var (
	enemyIdleColor  = color.RGBA{R: 150, G: 95, B: 95, A: 255} // muted: wandering
	enemyChaseColor = color.RGBA{R: 230, G: 60, B: 60, A: 255} // bright: alerted
	enemyDeadColor  = color.RGBA{R: 70, G: 45, B: 45, A: 255}  // dark: corpse

	enemyIdleImg  *ebiten.Image
	enemyChaseImg *ebiten.Image
	enemyDeadImg  *ebiten.Image
)

func enemyStateImage(s State[*Enemy]) *ebiten.Image {
	switch s {
	case stateEnemyChase:
		if enemyChaseImg == nil {
			enemyChaseImg = solidImage(enemySize, enemyChaseColor)
		}

		return enemyChaseImg
	case stateEnemyDead:
		if enemyDeadImg == nil {
			enemyDeadImg = solidImage(enemySize, enemyDeadColor)
		}

		return enemyDeadImg
	default:
		if enemyIdleImg == nil {
			enemyIdleImg = solidImage(enemySize, enemyIdleColor)
		}

		return enemyIdleImg
	}
}

func solidImage(size int, c color.Color) *ebiten.Image {
	img := ebiten.NewImage(size, size)
	img.Fill(c)

	return img
}

// enemyIdle wanders randomly until a live player shows up.
type enemyIdle struct{}

func (enemyIdle) Enter(e *Enemy) { e.wanderTimer = 0 } // repick a heading next tick

func (enemyIdle) Update(e *Enemy, dt float64) State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	if nearestPlayerInRoom(e) != nil {
		return stateEnemyChase
	}

	e.wanderTimer -= dt
	if e.wanderTimer <= 0 {
		e.wanderTimer = wanderInterval
		e.wanderDir = randomHeading()
	}

	e.steer(e.wanderDir, idleSpeed)

	return stateEnemyIdle
}

// enemyChase homes on the nearest player and deals contact damage; falls back
// to idle if every player is gone (e.g. all dead).
type enemyChase struct{}

func (enemyChase) Enter(*Enemy) {}

func (enemyChase) Update(e *Enemy, _ float64) State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyIdle
	}

	to := target.Transform().Position.Sub(e.Transform().Position)
	e.steer(normalize(to), enemySpeed)

	if to.Length() < contactRange {
		target.TakeHit(contactDamage, normalize(to).Scale(contactKnockback))
	}

	return stateEnemyChase
}

// enemyDead is the corpse: stop moving and stay put. Collision is dropped in
// Layer/Mask, so it's a pure decoration the FSM never leaves. ponytail: corpses
// never despawn/fade -- add a cleanup timer if they ever pile up.
type enemyDead struct{}

func (enemyDead) Enter(e *Enemy) {
	e.Velocity = engine.Vector2{}
	e.SetZIndex(zCorpse)
}

func (enemyDead) Update(*Enemy, float64) State[*Enemy] { return stateEnemyDead }

// randomHeading returns a random unit direction, or zero (a brief pause) with
// idlePauseChance.
func randomHeading() engine.Vector2 {
	if rand.Float64() < idlePauseChance {
		return engine.Vector2{}
	}

	a := rand.Float64() * 2 * math.Pi

	return engine.Vector2{X: math.Cos(a), Y: math.Sin(a)}
}

// separation sums a repulsion away from every other enemy within
// separationRadius, each weighted by closeness (stronger the nearer it is).
// O(n) over enemies per enemy -- O(n^2) a frame, fine for a room's worth.
func separation(e *Enemy) engine.Vector2 {
	var enemies []*Enemy

	collectEnemies(rootOf(e), &enemies)

	pos := e.Transform().Position

	var push engine.Vector2

	for _, o := range enemies {
		if o == e {
			continue
		}

		away := pos.Sub(o.Transform().Position)

		dist := away.Length()
		if dist > 0 && dist < separationRadius {
			push = push.Add(normalize(away).Scale(1 - dist/separationRadius))
		}
	}

	return push
}

func collectEnemies(n engine.Node, out *[]*Enemy) {
	if e, ok := n.(*Enemy); ok && !e.IsDead() {
		*out = append(*out, e)
	}

	for _, c := range n.Children() {
		collectEnemies(c, out)
	}
}

// nearestPlayerInRoom returns the closest live player tagged with the enemy's
// own room, or nil. Room-scoped so an enemy never chases a player off in a
// different room, which it couldn't reach anyway.
func nearestPlayerInRoom(e *Enemy) *Player {
	var players []*Player

	collectPlayers(rootOf(e), &players)

	origin := e.Transform().Position

	var best *Player

	bestDist := math.MaxFloat64

	for _, p := range players {
		if p.room != e.room {
			continue
		}

		if d := p.Transform().Position.Sub(origin).Length(); d < bestDist {
			bestDist, best = d, p
		}
	}

	return best
}

// rootOf walks up to the top of the tree (the SceneManager Root).
func rootOf(n engine.Node) engine.Node {
	for n.Parent() != nil {
		n = n.Parent()
	}

	return n
}

func collectPlayers(n engine.Node, out *[]*Player) {
	if p, ok := n.(*Player); ok && !p.IsDead() {
		*out = append(*out, p)
	}

	for _, c := range n.Children() {
		collectPlayers(c, out)
	}
}
