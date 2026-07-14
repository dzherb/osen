package enemy

import (
	"embed"
	"math"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

//go:embed assets/rat/*.png
var ratAssets embed.FS //nolint:gochecknoglobals

// ratFrameSet is the rat's whole wardrobe, decoded once and shared by every
// instance (like player.loadPlayerFrames). Every frame ships facing left;
// ratView mirrors them via Sprite.Scale.X for a rat facing right.
type ratFrameSet struct {
	idle      *ebiten.Image
	walk      [3]*ebiten.Image
	alertIdle *ebiten.Image
	run       [3]*ebiten.Image
}

var (
	ratFramesOnce sync.Once   //nolint:gochecknoglobals
	ratFrames     ratFrameSet //nolint:gochecknoglobals
)

func loadRatFrames() ratFrameSet {
	ratFramesOnce.Do(func() {
		idle := engine.MustLoadImage(ratAssets, "assets/rat/idle.png")
		alertIdle := engine.MustLoadImage(ratAssets, "assets/rat/alert_idle.png")
		ratFrames = ratFrameSet{
			idle: idle,
			walk: [3]*ebiten.Image{
				engine.MustLoadImage(ratAssets, "assets/rat/walk1.png"),
				idle,
				engine.MustLoadImage(ratAssets, "assets/rat/walk2.png"),
			},
			alertIdle: alertIdle,
			run: [3]*ebiten.Image{
				engine.MustLoadImage(ratAssets, "assets/rat/run1.png"),
				alertIdle,
				engine.MustLoadImage(ratAssets, "assets/rat/run2.png"),
			},
		}
	})

	return ratFrames
}

// Rat tuning. Speed/Mass live on Stats (kinds.go); the burst mechanics are
// specific enough to this one behaviour to stay local to this file.
const (
	ratRunSpeed = 680.0 // world units/sec while bursting
	ratRunRange = 260.0 // the burst can only start this close to the target

	ratStaminaMax = 1.0

	// ratStaminaMin is the tank a burst needs to START (it still runs all the
	// way down to 0 once going -- see ratRun.Update). Without this gap a burst
	// that just drained to 0 would re-trigger the instant regen ticks it back
	// above 0, flapping between ratChase/ratRun every frame; requiring a real
	// chunk of the tank back first is the hysteresis that stops that.
	ratStaminaMin = 0.3

	ratStaminaDrainPerSec = 1 / 1.1 // a full tank empties after ~1.1s of bursting
	ratStaminaRegenPerSec = 1 / 2.2 // refilling (while walking) takes ~2x as long

	ratWalkFPS = 3.0
	ratRunFPS  = 6.0

	// Position-delta threshold for the view: a raw per-frame delta, not a
	// per-second speed -- same trick as Player's walkMoveEps. It only answers
	// "did the body actually displace this frame" (idle vs walking, e.g. a
	// chasing rat cornered against a wall) -- a physical fact the FSM state
	// can't know in advance, unlike *whether it's bursting*, which is the FSM
	// state itself (see viewRunning below).
	ratMoveEps = 1.5

	// The rat's ground point in SOURCE PIXELS (every frame is 221x90): the tail
	// eats the right ~40% of the frame, so the body -- not the geometric centre --
	// has to land on the hitbox/hurtbox, which puts the origin 31px left of the
	// middle. Mirroring is Scale.X = -1, which flips about the origin, so one pair
	// of numbers covers both facings.
	ratOriginX = 221.0/2 - 31.0
	ratOriginY = 86.0
)

// ratOrigin stands the body (not the tail, not the frame) on the ground point.
func ratOrigin() engine.Vector2 { return engine.Vector2{X: ratOriginX, Y: ratOriginY} }

// viewRunning is Rat's own wire-synced view bucket, one past the shared
// wander/alert/dead three in enemy.go. stateRatRun reports it via ViewState
// (see below), so NetworkSnapshot carries "is it bursting" for free -- a
// co-op client picks the run animation off the synced state instead of
// guessing it from position deltas.
const viewRunning = 3

var (
	stateRatChase core.State[*Enemy] = ratChase{} //nolint:gochecknoglobals
	stateRatRun   core.State[*Enemy] = ratRun{}   //nolint:gochecknoglobals
)

// ratChase is Rat's baseline aggro state: walk speed, always re-aiming at the
// player, refilling stamina. It ducks into stateRatRun once close enough with
// at least ratStaminaMin in the tank.
type ratChase struct{}

func (ratChase) Enter(*Enemy) {}

func (ratChase) Update(e *Enemy, dt float64) core.State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	// Steer at the target on the GROUND -- every enemy does, low or tall. A rat
	// being short is a drawing fact, not a steering one (see core/elevation.go).
	to := target.Transform().Position.Sub(e.Transform().Position)
	e.steer(core.Normalize(to), e.Stats.Speed)
	// Contact damage handled by the contact hitbox (syncContact).

	rv := ratViewOf(e)
	rv.stamina = math.Min(ratStaminaMax, rv.stamina+ratStaminaRegenPerSec*dt)

	if to.Length() < ratRunRange && rv.stamina >= ratStaminaMin {
		return stateRatRun
	}

	return stateRatChase
}

// ratRun is the burst: once triggered it keeps re-aiming at the player at
// ratRunSpeed -- never a locked-direction lunge -- until the stamina it
// drains each tick runs dry, regardless of range: a burst that started close
// doesn't cut out just because the chase carried it (or the player) out of
// ratRunRange. Only an empty tank or losing the target ends it.
type ratRun struct{}

func (ratRun) Enter(*Enemy) {}

func (ratRun) Update(e *Enemy, dt float64) core.State[*Enemy] {
	if e.IsDead() {
		return stateEnemyDead
	}

	target := nearestPlayerInRoom(e)
	if target == nil {
		return stateEnemyWander
	}

	to := target.Transform().Position.Sub(e.Transform().Position)
	e.steer(core.Normalize(to), ratRunSpeed)
	// Contact damage handled by the contact hitbox (syncContact).

	rv := ratViewOf(e)
	rv.stamina = math.Max(0, rv.stamina-ratStaminaDrainPerSec*dt)

	if rv.stamina <= 0 {
		return stateRatChase
	}

	return stateRatRun
}

// ViewState reports the burst as its own wire bucket (see viewRunning).
func (ratRun) ViewState() int { return viewRunning }

// ratView is Rat's View: it drives the sprite each tick, and -- since a
// Kind's View is built once per Enemy -- it's also the one place the burst's
// stamina lives, read/written by ratChase/ratRun above through ratViewOf.
// Enemy never has a stamina field, or any other Rat-only field: this struct
// is the whole of what makes a Rat a Rat, on top of the shared chassis.
type ratView struct {
	stamina    float64
	facingLeft bool
	animAcc    float64
	animFrame  int
	animPos    engine.Vector2
}

func newRatView() View {
	return &ratView{stamina: ratStaminaMax, facingLeft: true}
}

// ratViewOf fetches e's ratView. Only Rat's own states call this, so the
// assertion always holds; a panic here means a state got wired to the wrong
// kind, which is a bug to fix, not a condition to handle.
func ratViewOf(e *Enemy) *ratView {
	return e.view.(*ratView) //nolint:forcetypeassert
}

// UpdateView picks Rat's frame off the synced view state (run vs everything
// else) and on-screen motion (idle vs walking), then mirrors + re-centres the
// sprite for the current facing.
func (rv *ratView) UpdateView(e *Enemy, dt float64) {
	vs := e.viewState()
	if vs == viewDead {
		if e.shownState != viewDead {
			e.shownState = viewDead
			e.sprite.Image = e.imgDead
			e.sprite.Origin = engine.BottomOrigin(e.imgDead)
			e.SetZIndex(
				core.ZCorpse,
			) // client corpses sink behind living bodies too
		}

		return
	}

	e.shownState = vs

	pos := e.Transform().Position
	delta := pos.Sub(rv.animPos)
	rv.animPos = pos

	if math.Abs(delta.X) > ratMoveEps {
		rv.facingLeft = delta.X < 0
	}

	frames := loadRatFrames()
	moving := delta.Length() > ratMoveEps

	switch {
	case vs == viewRunning:
		rv.animate(e, frames.run[:], ratRunFPS, dt)
	case moving:
		rv.animate(e, frames.walk[:], ratWalkFPS, dt)
	case vs == viewAlert: // aggroed but not moving: blocked, e.g. cornered
		e.sprite.Image = frames.alertIdle
	default:
		e.sprite.Image = frames.idle
	}

	// Mirror for the facing: the origin is inside the body, so a flipped rat keeps
	// its body on the ground point with no counter-offset.
	e.sprite.Origin = ratOrigin()

	if rv.facingLeft {
		e.sprite.Transform().Scale.X = 1
	} else {
		e.sprite.Transform().Scale.X = -1
	}
}

// animate cycles a frame set at fps. Frame sets swap at run-time (walk <->
// run), so this drives Sprite.Image directly instead of engine.AnimatedSprite,
// which owns a fixed slice.
func (rv *ratView) animate(e *Enemy, frames []*ebiten.Image, fps, dt float64) {
	rv.animAcc += dt * fps
	steps := int(rv.animAcc)
	rv.animAcc -= float64(steps)
	rv.animFrame = (rv.animFrame + steps) % len(frames)
	e.sprite.Image = frames[rv.animFrame]
}
