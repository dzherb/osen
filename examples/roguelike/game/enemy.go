package game

import (
	"image/color"
	"math"
	"math/rand"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Shared enemy tuning (all kinds).
const (
	enemyIFrames     = 0.05 // tiny; JustEntered already makes one swing hit once
	contactDamage    = 1
	contactRange     = 28  // center distance for a touch (> playerHalf+enemyHalf)
	contactKnockback = 280 // beats playerSpeed briefly so a touch shoves the player
	enemySize        = 22

	// Separation steering: veer away from neighbours within separationRadius so
	// enemies spread out instead of piling up. Weight > 1 lets a very close
	// neighbour briefly override the chase.
	separationRadius = 42
	separationWeight = 1.5

	// Idle wandering (shared): amble slowly, repicking a heading (sometimes a
	// pause) every wanderInterval seconds.
	idleSpeed       = 40
	wanderInterval  = 1.3
	idlePauseChance = 0.35

	idleTint = 0.7  // wandering color = base * this (muted)
	deadTint = 0.35 // corpse color = base * this (dark)
)

// Per-kind tuning.
const (
	chaserHP    = 6
	chaserSpeed = 85

	dasherHP           = 5
	dasherSpeed        = 55  // chases slower than a chaser
	dasherDashCooldown = 2.6 // seconds of chasing between charges (rare)
	dasherWindup       = 0.45
	dasherBrake        = 0.82 // per-frame velocity decay while winding up (smooth stop)
	dasherDashTime     = 0.3
	dasherDashSpeed    = 360 // straight-line charge speed
	dasherDashDamage   = 2
	dasherDashKnock    = 820
	dasherRecoverTime  = 0.5

	shooterHP           = 4
	shooterSpeed        = 55
	shooterRangeMin     = 170 // back off if the player is closer than this
	shooterRangeMax     = 300 // approach if the player is farther than this
	shooterFireCooldown = 1.4
)

var (
	chaserColor  = color.RGBA{R: 220, G: 70, B: 70, A: 255}
	dasherColor  = color.RGBA{R: 235, G: 140, B: 45, A: 255}
	shooterColor = color.RGBA{R: 170, G: 95, B: 215, A: 255}
)

// Enemy is the shared chassis for every kind: a kinematic RigidBody with Health
// and a state machine. A "kind" is just a set of FSM states + stats + color
// wired up in the constructor; the wander and dead states are shared. ponytail:
// split into a game/enemy package once this file gets unwieldy.
type Enemy struct {
	engine.BaseNode
	engine.RigidBody
	engine.CollisionState
	Health

	fsm   Machine[*Enemy]
	kbVel engine.Vector2
	room  *Room // which room this enemy belongs to (set at spawn)

	speed float64       // base move speed for this kind
	aggro State[*Enemy] // state entered when a player appears (the kind's behaviour)

	wanderDir   engine.Vector2 // current idle heading (zero = pausing)
	wanderTimer float64        // seconds until the next heading repick

	stateTimer float64        // generic per-state countdown (windup/charge/recover)
	dashDir    engine.Vector2 // locked charge direction (dasher)

	// Net role. Server/single-player run the FSM (AuthorityServer); a client
	// enemy is driven by interpolated snapshots (AuthorityRemote) and shows its
	// state from netState rather than the FSM. kind tags the wire/spawn registry.
	kind     string
	auth     engine.Authority
	netState int // view state from the server: 0 wander, 1 alert, 2 dead

	sprite                     *engine.Sprite // nil on a headless server
	shownState                 int            // which view state's image is displayed
	imgIdle, imgAlert, imgDead *ebiten.Image
}

// NewChaser walks straight at the nearest player and deals contact damage.
func NewChaser() *Enemy {
	return newEnemy(KindChaser, chaserHP, chaserSpeed, chaserColor, stateChaserChase)
}

// NewDasher chases slowly, then now and then brakes, winds up, and charges in a
// straight line -- fast and hard-hitting, but the slow-down telegraphs it.
func NewDasher() *Enemy {
	return newEnemy(KindDasher, dasherHP, dasherSpeed, dasherColor, stateDasherChase)
}

// NewShooter keeps its distance and fires projectiles at the player.
func NewShooter() *Enemy {
	return newEnemy(KindShooter, shooterHP, shooterSpeed, shooterColor, stateShooterTrack)
}

// NewNetEnemy builds a client-side enemy of the given kind (auth Remote): it
// shows the right colour but never runs AI -- position and state come from the
// server. Returns false for an unknown kind.
func NewNetEnemy(kind string) (*Enemy, bool) {
	var e *Enemy

	switch kind {
	case KindChaser:
		e = NewChaser()
	case KindDasher:
		e = NewDasher()
	case KindShooter:
		e = NewShooter()
	default:
		return nil, false
	}

	e.auth = engine.AuthorityRemote

	return e, true
}

func newEnemy(kind string, maxHP int, speed float64, c color.RGBA, aggro State[*Enemy]) *Enemy {
	e := engine.InitNode(&Enemy{
		Health:     NewHealth(maxHP),
		kind:       kind,
		auth:       engine.AuthorityServer,
		speed:      speed,
		aggro:      aggro,
		shownState: -1, // force the first updateView to set the image
	})

	if !Headless {
		e.imgIdle = solidImage(enemySize, dim(c, idleTint))
		e.imgAlert = solidImage(enemySize, c)
		e.imgDead = solidImage(enemySize, dim(c, deadTint))

		e.sprite = engine.NewSprite(e.imgIdle)
		e.AddChild(e.sprite)
	}

	e.fsm.Start(e, stateEnemyWander)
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
func (e *Enemy) Mask() uint32 {
	if e.IsDead() {
		return 0
	}

	return layerWall | layerEnemy | layerPlayer
}

// TakeHit satisfies Damageable: a player's swing lands here, drawing blood.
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
	if e.auth == engine.AuthorityRemote {
		e.updateView() // client: just reflect the server's state, no AI

		return
	}

	e.tickInvuln(dt)
	e.kbVel = e.kbVel.Scale(knockbackDecay)
	e.fsm.Tick(e, dt) // death is a state, not a despawn -- see enemyDead
	e.updateView()
}

// --- Synchronizable ---------------------------------------------------------

func (e *Enemy) Authority() engine.Authority { return e.auth }

func (e *Enemy) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{
		Kind:  e.kind,
		Pos:   e.Transform().Position,
		Extra: map[string]float64{"state": float64(e.viewState())},
	}
}

func (e *Enemy) ApplyNetworkSnapshot(s engine.Snapshot) {
	e.Transform().Position = s.Pos
	e.netState = int(math.Round(s.Extra["state"]))
}

// viewState collapses the enemy's state to the three the view cares about
// (0 wander, 1 alert, 2 dead). On the server it reads the FSM; on a client it
// reads the synced netState. This is what crosses the wire as the snapshot
// "state", so colour transfers without sending the whole FSM.
func (e *Enemy) viewState() int {
	if e.auth == engine.AuthorityRemote {
		return e.netState
	}

	switch e.fsm.Current() {
	case stateEnemyDead:
		return 2
	case stateEnemyWander:
		return 0
	default:
		return 1
	}
}

// updateView (render layer) picks the enemy's image from its view state: dead =
// dark, wandering = muted, anything else (aggressive) = bright. No-op on a
// headless server (nil sprite).
func (e *Enemy) updateView() {
	if e.sprite == nil {
		return
	}

	vs := e.viewState()
	if vs == e.shownState {
		return
	}

	e.shownState = vs

	switch vs {
	case 2:
		e.sprite.Image = e.imgDead
		e.SetZIndex(zCorpse) // client corpses sink behind living bodies too
	case 0:
		e.sprite.Image = e.imgIdle
	default:
		e.sprite.Image = e.imgAlert
	}
}

// steer drives the body toward dir (a unit heading, or zero to hold) at speed,
// blended with separation from nearby enemies and the knockback impulse.
func (e *Enemy) steer(dir engine.Vector2, speed float64) {
	s := separation(e).Scale(separationWeight).Add(dir)
	e.Velocity = normalize(s).Scale(speed).Add(e.kbVel)
}

// Enemy states. Singletons: per-enemy data lives on the Enemy, not here.
var (
	stateEnemyWander State[*Enemy] = enemyWander{}
	stateEnemyDead   State[*Enemy] = enemyDead{}

	stateChaserChase State[*Enemy] = chaserChase{}

	stateDasherChase   State[*Enemy] = dasherChase{}
	stateDasherAim     State[*Enemy] = dasherAim{}
	stateDasherCharge  State[*Enemy] = dasherCharge{}
	stateDasherRecover State[*Enemy] = dasherRecover{}

	stateShooterTrack State[*Enemy] = shooterTrack{}
)

// enemyWander (shared) ambles randomly until a live player appears, then hands
// off to the kind's aggressive state.
type enemyWander struct{}

func (enemyWander) Enter(e *Enemy) { e.wanderTimer = 0 }

func (enemyWander) Update(e *Enemy, dt float64) State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	if nearestPlayerInRoom(e) != nil {
		return e.aggro
	}

	e.wanderTimer -= dt
	if e.wanderTimer <= 0 {
		e.wanderTimer = wanderInterval
		e.wanderDir = randomHeading()
	}

	e.steer(e.wanderDir, idleSpeed)

	return stateEnemyWander
}

// enemyDead (shared) is the corpse: stop and stay. Collision is dropped in
// Layer/Mask, so it's pure decoration the FSM never leaves. ponytail: corpses
// never despawn/fade -- add a cleanup timer if they ever pile up.
type enemyDead struct{}

func (enemyDead) Enter(e *Enemy) {
	e.Velocity = engine.Vector2{}
	e.SetZIndex(zCorpse)
}

func (enemyDead) Update(*Enemy, float64) State[*Enemy] { return stateEnemyDead }

// chaserChase homes on the nearest player and deals contact damage.
type chaserChase struct{}

func (chaserChase) Enter(*Enemy) {}

func (chaserChase) Update(e *Enemy, _ float64) State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	to := target.Transform().Position.Sub(e.Transform().Position)
	e.steer(normalize(to), e.speed)

	if to.Length() < contactRange {
		target.TakeHit(contactDamage, normalize(to).Scale(contactKnockback))
	}

	return stateChaserChase
}

// dasherChase chases like a chaser (slower), counting down to the next charge.
type dasherChase struct{}

func (dasherChase) Enter(e *Enemy) { e.stateTimer = dasherDashCooldown }

func (dasherChase) Update(e *Enemy, dt float64) State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	to := target.Transform().Position.Sub(e.Transform().Position)
	e.steer(normalize(to), e.speed)

	if to.Length() < contactRange {
		target.TakeHit(contactDamage, normalize(to).Scale(contactKnockback))
	}

	e.stateTimer -= dt
	if e.stateTimer <= 0 {
		return stateDasherAim
	}

	return stateDasherChase
}

// dasherAim brakes smoothly to a near-stop while locking onto the player (the
// tell), then charges.
type dasherAim struct{}

func (dasherAim) Enter(e *Enemy) { e.stateTimer = dasherWindup }

func (dasherAim) Update(e *Enemy, dt float64) State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	// Smooth brake: decay the chase momentum toward zero instead of snapping.
	e.Velocity = e.Velocity.Scale(dasherBrake).Add(e.kbVel)
	e.dashDir = normalize(target.Transform().Position.Sub(e.Transform().Position))

	e.stateTimer -= dt
	if e.stateTimer <= 0 {
		return stateDasherCharge
	}

	return stateDasherAim
}

// dasherCharge rushes in the locked direction, hitting hard on contact.
type dasherCharge struct{}

func (dasherCharge) Enter(e *Enemy) { e.stateTimer = dasherDashTime }

func (dasherCharge) Update(e *Enemy, dt float64) State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	e.Velocity = e.dashDir.Scale(dasherDashSpeed).Add(e.kbVel)

	if target := nearestPlayerInRoom(e); target != nil {
		to := target.Transform().Position.Sub(e.Transform().Position)
		if to.Length() < contactRange {
			target.TakeHit(dasherDashDamage, normalize(to).Scale(dasherDashKnock))
		}
	}

	e.stateTimer -= dt
	if e.stateTimer <= 0 {
		return stateDasherRecover
	}

	return stateDasherCharge
}

// dasherRecover is a brief vulnerable pause, then back to chasing.
type dasherRecover struct{}

func (dasherRecover) Enter(e *Enemy) {
	e.stateTimer = dasherRecoverTime
	e.Velocity = engine.Vector2{}
}

func (dasherRecover) Update(e *Enemy, dt float64) State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	e.Velocity = e.kbVel

	e.stateTimer -= dt
	if e.stateTimer <= 0 {
		return stateDasherChase
	}

	return stateDasherRecover
}

// shooterTrack holds a mid-range band from the player and fires on a cooldown.
type shooterTrack struct{}

func (shooterTrack) Enter(e *Enemy) { e.stateTimer = shooterFireCooldown }

func (shooterTrack) Update(e *Enemy, dt float64) State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	to := target.Transform().Position.Sub(e.Transform().Position)
	dir := normalize(to)

	switch dist := to.Length(); {
	case dist > shooterRangeMax:
		e.steer(dir, e.speed) // too far: approach
	case dist < shooterRangeMin:
		e.steer(dir.Scale(-1), e.speed) // too close: back off
	default:
		e.steer(engine.Vector2{}, idleSpeed) // in band: hold (separation only)
	}

	e.stateTimer -= dt
	if e.stateTimer <= 0 {
		e.stateTimer = shooterFireCooldown
		e.fire(dir)
	}

	return stateShooterTrack
}

// fire spawns a projectile from the enemy toward dir (a unit vector).
func (e *Enemy) fire(dir engine.Vector2) {
	if parent := e.Parent(); parent != nil {
		parent.QueueAddChild(newProjectile(e.Transform().Position, dir.Scale(shotSpeed)))
	}
}

// nearestPlayerInRoom returns the closest live player tagged with the enemy's
// own room, or nil. Room-scoped so an enemy never chases a player it can't reach.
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

// separation sums a repulsion away from every other live enemy within
// separationRadius, weighted by closeness. O(n^2) a frame, fine for a room.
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

func collectPlayers(n engine.Node, out *[]*Player) {
	if p, ok := n.(*Player); ok && !p.IsDead() {
		*out = append(*out, p)
	}

	for _, c := range n.Children() {
		collectPlayers(c, out)
	}
}

// rootOf walks up to the top of the tree (the SceneManager Root).
func rootOf(n engine.Node) engine.Node {
	for n.Parent() != nil {
		n = n.Parent()
	}

	return n
}

// randomHeading returns a random unit direction, or zero (a brief pause) with
// idlePauseChance.
func randomHeading() engine.Vector2 {
	if rand.Float64() < idlePauseChance {
		return engine.Vector2{}
	}

	a := rand.Float64() * 2 * math.Pi

	return engine.Vector2{X: math.Cos(a), Y: math.Sin(a)}
}

func solidImage(size int, c color.Color) *ebiten.Image {
	img := ebiten.NewImage(size, size)
	img.Fill(c)

	return img
}

// dim scales an RGBA's brightness by f (alpha unchanged).
func dim(c color.RGBA, f float64) color.RGBA {
	return color.RGBA{
		R: uint8(float64(c.R) * f),
		G: uint8(float64(c.G) * f),
		B: uint8(float64(c.B) * f),
		A: c.A,
	}
}
