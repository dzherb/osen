package enemy

import (
	"image/color"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/pickup"
)

// Kind is a data-driven enemy variant: stats + colour + the aggro state its
// behaviour lives in. Adding a variant of an existing behaviour (a tougher
// chaser, a teal shooter) is a new Kind value with the same Aggro -- no new code
// path. Adding a brand-new behaviour is a new Aggro state + a Kind that uses it.
type Kind struct {
	Tag   string
	Stats Stats
	Color color.RGBA
	Aggro core.State[*Enemy]

	// ArtH is the source height, in pixels, of this kind's sprite art -- what the
	// chassis needs to stand the art on the ground origin (core.SeatSprite). It is
	// a DRAWING fact and nothing else: gameplay never asks how tall an enemy is.
	ArtH float64

	// FreezeOnDeath stops the corpse the instant it dies instead of letting the
	// killing blow's knockback carry it. Default (false) = the body slides and
	// the impulse decays; set true for a kind that will play a death animation.
	FreezeOnDeath bool

	// NewView, if set, builds this kind's own View, replacing the shared
	// solid-rect look with real animated art (see enemy.go). Rat is the first
	// user; every other kind leaves it nil.
	NewView func() View
}

// enemyArtH is the placeholder square's source size: kinds with no real art draw
// a solid enemySize block, so the art is exactly as tall as the body.
const enemyArtH = enemySize

// The built-in kinds. Tags are the wire identifiers (core.Kind*).
var (
	Chaser = Kind{ //nolint:gochecknoglobals
		Tag:   core.KindChaser,
		Stats: Stats{MaxHP: 6, Speed: 85 * core.Scale, Mass: 1},
		Color: color.RGBA{R: 220, G: 70, B: 70, A: 255},
		Aggro: stateChaserChase,
		ArtH:  enemyArtH,
	}
	Dasher = Kind{ //nolint:gochecknoglobals
		Tag: core.KindDasher,
		Stats: Stats{
			MaxHP: 5,
			Speed: 55 * core.Scale,
			Mass:  1.8,
		}, // chases slower than a chaser; heavy, hard to budge
		Color: color.RGBA{R: 235, G: 140, B: 45, A: 255},
		Aggro: stateDasherChase,
		ArtH:  enemyArtH,
	}
	Shooter = Kind{ //nolint:gochecknoglobals
		Tag:   core.KindShooter,
		Stats: Stats{MaxHP: 4, Speed: 55 * core.Scale, Mass: 0.7}, // frail; a swing sends it flying
		Color: color.RGBA{R: 170, G: 95, B: 215, A: 255},
		Aggro: stateShooterTrack,
		ArtH:  enemyArtH,
	}
	Rat = Kind{ //nolint:gochecknoglobals
		Tag:   core.KindRat,
		Stats: Stats{MaxHP: 3, Speed: 380, Mass: 0.6}, // fast, frail, skittish
		Color: color.RGBA{
			R: 140,
			G: 120,
			B: 110,
			A: 255,
		}, // corpse fallback only; wander/alert use the sprite
		Aggro:   stateRatChase,
		ArtH:    ratArtH,
		NewView: newRatView,
	}

	// Kinds is the spawn pool a room draws from and the lookup for NewNet.
	Kinds = []Kind{Chaser, Dasher, Shooter, Rat} //nolint:gochecknoglobals
)

// NewChaser walks straight at the nearest player and deals contact damage.
func NewChaser() *Enemy { return New(Chaser) }

// NewDasher chases slowly, then now and then brakes, winds up, and charges in a
// straight line -- fast and hard-hitting, but the slow-down telegraphs it.
func NewDasher() *Enemy { return New(Dasher) }

// NewShooter keeps its distance and fires projectiles at the player.
func NewShooter() *Enemy { return New(Shooter) }

// NewRat chases like a chaser (stateRatChase) but tires: within range and with
// fuel in the tank it ducks into a faster-running state (stateRatRun) that
// keeps re-aiming at the player -- Dasher's "temporary speed spike" idea
// without a locked-direction lunge -- until stamina runs out, regardless of
// range. See rat.go.
func NewRat() *Enemy { return New(Rat) }

// NewNet builds a client-side enemy of the given kind tag (remote): it shows the
// right colour but never runs AI -- position and state come from the server.
// Returns false for an unknown tag.
func NewNet(tag string) (*Enemy, bool) {
	for _, k := range Kinds {
		if k.Tag == tag {
			return New(k), true // client spawn path flips it remote
		}
	}

	return nil, false
}

// Per-kind tuning. Shared by every instance of a kind (a variant tweaks Stats,
// not these timings -- promote one to Stats if that ever changes).
const (
	dasherDashCooldown = 2.6 // seconds of chasing between charges (rare)
	dasherWindup       = 0.45
	dasherBrake        = 0.82 // per-frame velocity decay while winding up (smooth stop)
	dasherDashTime     = 0.3
	dasherDashSpeed    = 360 * core.Scale // straight-line charge speed
	dasherDashDamage   = 2
	dasherDashKnock    = 820 * core.Scale
	dasherRecoverTime  = 0.5

	shooterRangeMin     = 170 * core.Scale // back off if the player is closer than this
	shooterRangeMax     = 300 * core.Scale // approach if the player is farther than this
	shooterFireCooldown = 1.4
)

// Enemy states. Singletons: per-enemy data lives on the Enemy, not here.
var (
	stateEnemyWander core.State[*Enemy] = enemyWander{} //nolint:gochecknoglobals
	stateEnemyDead   core.State[*Enemy] = enemyDead{}   //nolint:gochecknoglobals

	stateChaserChase core.State[*Enemy] = chaserChase{} //nolint:gochecknoglobals

	stateDasherChase   core.State[*Enemy] = dasherChase{}   //nolint:gochecknoglobals
	stateDasherAim     core.State[*Enemy] = dasherAim{}     //nolint:gochecknoglobals
	stateDasherCharge  core.State[*Enemy] = dasherCharge{}  //nolint:gochecknoglobals
	stateDasherRecover core.State[*Enemy] = dasherRecover{} //nolint:gochecknoglobals

	stateShooterTrack core.State[*Enemy] = shooterTrack{} //nolint:gochecknoglobals
)

// enemyWander (shared) ambles randomly until a live player appears, then hands
// off to the kind's aggressive state.
type enemyWander struct{}

func (enemyWander) Enter(e *Enemy) { e.wanderTimer = 0 }

func (enemyWander) Update(e *Enemy, dt float64) core.State[*Enemy] {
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
	if e.freezeOnDeath {
		e.Velocity = engine.Vector2{}
	}

	e.Clear() // a corpse doesn't keep burning/slowed

	e.SetZIndex(core.ZCorpse)

	if parent := e.Parent(); parent != nil {
		pickup.Drop(parent, e.Transform().Position)
	}
}

// Update keeps the corpse coasting on the killing blow's knockback until the
// impulse (decayed each frame in Enemy.Update) runs out -- unless the kind
// freezes on death.
func (enemyDead) Update(e *Enemy, _ float64) core.State[*Enemy] {
	if !e.freezeOnDeath {
		e.Velocity = e.kbVel
	}

	return stateEnemyDead
}

// chaserChase homes on the nearest player and deals contact damage.
type chaserChase struct{}

func (chaserChase) Enter(*Enemy) {}

func (chaserChase) Update(e *Enemy, _ float64) core.State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	to := target.Transform().Position.Sub(e.Transform().Position)
	e.steer(core.Normalize(to), e.Stats.Speed)
	// Contact damage is dealt by the enemy's persistent contact hitbox (see
	// syncContact), not a range check here.

	return stateChaserChase
}

// dasherChase chases like a chaser (slower), counting down to the next charge.
type dasherChase struct{}

func (dasherChase) Enter(e *Enemy) { e.stateTimer = dasherDashCooldown }

func (dasherChase) Update(e *Enemy, dt float64) core.State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	to := target.Transform().Position.Sub(e.Transform().Position)
	e.steer(core.Normalize(to), e.Stats.Speed)
	// Contact damage handled by the contact hitbox (syncContact).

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

func (dasherAim) Update(e *Enemy, dt float64) core.State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	// Smooth brake: decay the chase momentum toward zero instead of snapping.
	e.Velocity = e.Velocity.Scale(dasherBrake).Add(e.kbVel)
	e.dashDir = core.Normalize(target.Transform().Position.Sub(e.Transform().Position))

	e.stateTimer -= dt
	if e.stateTimer <= 0 {
		return stateDasherCharge
	}

	return stateDasherAim
}

// dasherCharge rushes in the locked direction, hitting hard on contact.
type dasherCharge struct{}

func (dasherCharge) Enter(e *Enemy) { e.stateTimer = dasherDashTime }

func (dasherCharge) Update(e *Enemy, dt float64) core.State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	e.Velocity = e.dashDir.Scale(dasherDashSpeed).Add(e.kbVel)
	// The charge's heavy contact damage is dealt by the contact hitbox, which
	// syncContact bumps to the dash payload for this state.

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

func (dasherRecover) Update(e *Enemy, dt float64) core.State[*Enemy] {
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

func (shooterTrack) Update(e *Enemy, dt float64) core.State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	to := target.Transform().Position.Sub(e.Transform().Position)
	dir := core.Normalize(to)

	switch dist := to.Length(); {
	case dist > shooterRangeMax:
		e.steer(dir, e.Stats.Speed) // too far: approach
	case dist < shooterRangeMin:
		e.steer(dir.Scale(-1), e.Stats.Speed) // too close: back off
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
