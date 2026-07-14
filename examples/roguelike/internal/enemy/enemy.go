// Package enemy holds the enemy chassis and its data-driven kinds. An Enemy is a
// kinematic RigidBody with Health and an FSM; a Kind is just stats + colour + an
// aggro state, so a new variant (a tougher chaser, a differently-coloured
// shooter) is a Kind value, not new code. It imports player for AI targeting;
// player never imports enemy.
package enemy

import (
	"math"
	"math/rand"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// Shared enemy tuning (all kinds).
const (
	enemyIFrames     = 0.05 // tiny; JustEntered already makes one swing hit once
	contactDamage    = 1
	contactRange     = 10 * core.Scale
	contactKnockback = 280 * core.Scale // beats player speed briefly so a touch shoves the player
	enemySize        = 22 * core.Scale

	// Separation steering: veer away from neighbours within separationRadius so
	// enemies spread out instead of piling up. Weight > 1 lets a very close
	// neighbour briefly override the chase.
	separationRadius = 42 * core.Scale
	separationWeight = 1.5

	// Idle wandering (shared): amble slowly, repicking a heading (sometimes a
	// pause) every wanderInterval seconds.
	idleSpeed       = 40 * core.Scale
	wanderInterval  = 1.3
	idlePauseChance = 0.35

	idleTint = 0.7  // wandering color = base * this (muted)
	deadTint = 0.35 // corpse color = base * this (dark)
)

// Stats is a kind's tunable profile -- the variant seam. MaxHP/Speed are what a
// "same kind, different stats" variant tweaks; per-behaviour timings (dash, fire
// rate) stay shared consts until a variant needs to vary them.
type Stats struct {
	MaxHP int
	Speed float64
	// Mass is knockback resistance: a hit's impulse is divided by it.
	// 1 = baseline, higher = budges less.
	Mass float64
}

// Enemy is the shared chassis for every kind: a kinematic RigidBody with Health
// and a state machine. A "kind" is a set of stats + colour + an aggro state
// wired up at construction; the wander and dead states are shared across kinds.
type Enemy struct {
	engine.BaseNode
	engine.RigidBody
	engine.CollisionState
	core.Health
	core.Buffs
	core.NetRole
	core.Elevation // ground clearance + body height; see core/elevation.go

	Stats Stats

	fsm   core.Machine[*Enemy]
	kbVel engine.Vector2
	room  engine.Node // which room this enemy belongs to (world.*Room, opaque here)

	// contact is a persistent hitbox child dealing touch damage; contactOn gates
	// it per state (a wandering or winding-up enemy doesn't hurt). syncContact
	// wires both from the FSM each server tick.
	contact   *core.Hitbox
	contactOn bool

	aggro core.State[*Enemy] // state entered when a player appears (the kind's behaviour)

	wanderDir   engine.Vector2 // current idle heading (zero = pausing)
	wanderTimer float64        // seconds until the next heading repick

	stateTimer float64        // generic per-state countdown (windup/charge/recover)
	dashDir    engine.Vector2 // locked charge direction (dasher)

	// kind tags the wire/spawn registry. netState is the view state synced from
	// the server (0 wander, 1 alert, 2 dead) for a remote copy.
	kind          string
	netState      int
	freezeOnDeath bool // corpse stops instantly instead of sliding (see Kind)

	sprite                     *engine.Sprite // nil on a headless server
	shownState                 int            // which view state's image is displayed
	imgIdle, imgAlert, imgDead *ebiten.Image

	// view, if the kind supplied one (Kind.NewView), replaces the solid-rect
	// look above with its own rendering -- see updateView. It's a generic
	// interface, not a Rat-specific field: any kind-specific per-instance data
	// (Rat's stamina, its facing/animation counters) lives on the concrete
	// type behind it, never here.
	view View
}

// View renders an Enemy's sprite each tick in place of the shared solid-rect
// look (muted wandering / bright aggroed / dark dead). A Kind builds its own
// via NewView; since that happens once per Enemy, the concrete type is also
// the natural home for whatever per-instance data the behaviour needs (see
// rat.go's ratView), so Enemy never has to grow a field per kind.
type View interface {
	UpdateView(e *Enemy, dt float64)
}

// viewStater lets a kind's own aggro state report a wire-synced view bucket
// finer than the shared wander/alert/dead three (e.g. Rat's run burst),
// without this file ever needing to know which kind or which state -- a
// state that doesn't implement it just collapses to viewAlert, as before.
type viewStater interface {
	ViewState() int
}

// New builds an authoritative enemy of kind k (server / single-player).
func New(k Kind) *Enemy {
	e := engine.InitNode(&Enemy{
		Stats:         k.Stats,
		Health:        core.NewHealth(k.Stats.MaxHP),
		kind:          k.Tag,
		aggro:         k.Aggro,
		freezeOnDeath: k.FreezeOnDeath,
		shownState:    -1, // force the first updateView to set the image
	})
	e.SetServer()

	if k.NewView != nil {
		e.view = k.NewView()
	}

	if !core.Headless {
		e.imgIdle = core.SolidImage(enemySize, core.Dim(k.Color, idleTint))
		e.imgAlert = core.SolidImage(enemySize, k.Color)
		e.imgDead = core.SolidImage(enemySize, core.Dim(k.Color, deadTint))

		e.sprite = engine.NewSprite(e.imgIdle)
		e.AddChild(e.sprite)
		// Stand the art on the ground point: the placeholder block is a square that
		// sits on the floor, so the middle of its bottom edge IS the origin. A kind
		// with real art (Rat) re-origins its own sprite in UpdateView.
		core.SeatSprite(e.sprite, engine.BottomOrigin(e.imgIdle), e.Z)
	}

	// Hurt area: a detect-only region a player swing lands on (LayerEnemyHurt),
	// keeping the body's own layer (LayerEnemy) purely physical -- walls, push-out,
	// separation. Same ground footprint as the body, because in a flat top-down
	// world they're the same patch of floor. Off once dead so a corpse takes no
	// more hits.
	e.AddChild(core.NewHurtbox(
		e,
		e.Shape(),
		core.LayerEnemyHurt,
		func() bool { return !e.IsDead() },
	))

	// Contact damage: a persistent radial hitbox centred on the body. syncContact
	// enables it and sets its payload per state; Enabled also keeps it inert on a
	// client copy (only the server resolves hits). It draws nothing (no Tint), so
	// it needs no Z: touching is a flat, top-down fact.
	e.contact = core.NewHitbox(core.HitboxParams{
		Hit: core.Hit{
			Damage:    contactDamage,
			Knockback: engine.Vector2{X: contactKnockback},
			Source:    e,
		},
		Shape:   engine.CircleShape{Radius: contactRange},
		Layer:   core.LayerEnemyHit,
		Mask:    core.LayerPlayerHurt,
		Radial:  true,
		Enabled: func() bool { return e.IsServer() && e.contactOn },
	})
	e.AddChild(e.contact)

	e.fsm.Start(e, stateEnemyWander)
	e.SetName("Enemy")

	return e
}

// EachReflection implements core.Reflective: the enemy's current sprite at its
// world transform and opacity, so puddles mirror it. Lift is the ground
// clearance, so a flying kind's reflection detaches from its shadow. No-op on a
// headless server.
func (e *Enemy) EachReflection(emit func(core.Reflection)) {
	if e.sprite == nil {
		return
	}

	emit(core.Reflection{
		Image:     e.sprite.Image,
		Transform: e.sprite.GlobalTransform(),
		Origin:    e.sprite.Origin,
		Alpha:     e.sprite.Alpha,
		Lift:      e.Z,
	})
}

// Shape is the ground footprint: one square of floor, centred on the origin,
// used as both the physics body and the hurtbox (see New).
func (e *Enemy) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: enemySize / 2, HalfHeight: enemySize / 2}
}

// Shadow sizes the ground shadow from the footprint; it centres on the origin
// for free, since that IS the ground point. A corpse casts none -- gated on the
// view state, like the depth sort, since a client's HP is unsynced.
func (e *Enemy) Shadow() float64 {
	if e.viewState() == viewDead {
		return 0
	}

	return enemySize
}

// Layer drops to 0 once dead so nothing collides against the corpse -- living
// bodies and swings pass straight through it.
func (e *Enemy) Layer() uint32 {
	if e.IsDead() {
		return 0
	}

	return core.LayerEnemy
}

// Mask (alive): push out of walls, other enemies (no clumping), and players (so
// an enemy stops at the player's body instead of climbing to its center). A
// corpse keeps only LayerWall so a sliding body still stops at walls.
func (e *Enemy) Mask() uint32 {
	if e.IsDead() {
		return core.LayerWall
	}

	return core.LayerWall | core.LayerEnemy | core.LayerPlayer
}

// Room/SetRoom tag which room this enemy belongs to (set at spawn). Compared by
// identity against a player's room for targeting.
func (e *Enemy) Room() engine.Node        { return e.room }
func (e *Enemy) SetRoom(room engine.Node) { e.room = room }

// TakeHit satisfies core.Hittable: a player's swing lands on the enemy's hurtbox
// and routes here, drawing blood. Reports whether it landed (i-frames can swallow
// it). Enemy i-frames are tiny (0.05s), so the Health gate -- not a hurtbox
// layer-off like the player's -- is what dedupes; a swing overlapping longer than
// that would otherwise re-hit.
func (e *Enemy) TakeHit(hit core.Hit) bool {
	if !e.Hurt(hit.Damage, enemyIFrames) {
		return false
	}

	e.kbVel = core.Resist(hit.Knockback, e.Stats.Mass)

	// Hang the blood off the enemy itself so the spray rides the body while the
	// knockback slides it. In single-player it just renders; in co-op it's a
	// OneShot Synchronizable the server replicates (anchored to this enemy) to
	// every client. Same call either way -- gameplay never sees the network. A
	// harder hit bleeds more.
	e.QueueAddChild(NewBloodBurst(hit.Knockback, float64(hit.Damage)))

	return true
}

func (e *Enemy) Update(dt float64) {
	// Top-down depth for the living; a corpse keeps ZCorpse (set on death). Gated
	// on the view state, not IsDead -- a client enemy's HP isn't synced, only its
	// state, so IsDead is unreliable there.
	if e.viewState() != viewDead {
		e.SetZIndex(core.DepthZ(e.Transform().Position.Y))
	}

	if e.IsRemote() {
		e.updateView(dt) // client: just reflect the server's state, no AI

		return
	}

	e.TickInvuln(dt)
	e.Tick(dt)
	e.kbVel = e.kbVel.Scale(core.KnockbackDecay)
	e.fsm.Tick(e, dt) // death is a state, not a despawn -- see enemyDead
	e.syncContact()
	e.updateView(dt)
}

// --- Synchronizable ---------------------------------------------------------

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

// syncContact drives the contact hitbox from the current state: on (with the
// right damage) only while the enemy is actively pressing an attack. This is the
// one place per-state contact damage lives, so the state Updates stay pure AI --
// no distance-check-then-TakeHit sprinkled through them.
func (e *Enemy) syncContact() {
	switch e.fsm.Current() {
	case stateChaserChase, stateDasherChase, stateRatChase, stateRatRun:
		e.contactOn = true
		e.contact.SetHit(core.Hit{
			Damage:    contactDamage,
			Knockback: engine.Vector2{X: contactKnockback},
			Source:    e,
		})
	case stateDasherCharge:
		e.contactOn = true
		e.contact.SetHit(core.Hit{
			Damage:    dasherDashDamage,
			Knockback: engine.Vector2{X: dasherDashKnock},
			Source:    e,
		})
	default: // wander, dasher aim/recover, shooter track, dead: no contact damage
		e.contactOn = false
	}
}

// The three states the view (and depth sort) collapse to; this is what crosses
// the wire as the snapshot "state", so colour transfers without the whole FSM.
const (
	viewWander = 0
	viewAlert  = 1
	viewDead   = 2
)

// viewState collapses the enemy's state to one of the view states above. On the
// server it reads the FSM; on a client it reads the synced netState.
func (e *Enemy) viewState() int {
	if e.IsRemote() {
		return e.netState
	}

	switch cur := e.fsm.Current(); cur {
	case stateEnemyDead:
		return viewDead
	case stateEnemyWander:
		return viewWander
	default:
		if vs, ok := cur.(viewStater); ok {
			return vs.ViewState()
		}

		return viewAlert
	}
}

// updateView (render layer) picks the enemy's image from its view state: dead =
// dark, wandering = muted, anything else (aggressive) = bright. No-op on a
// headless server (nil sprite).
func (e *Enemy) updateView(dt float64) {
	if e.sprite == nil {
		return
	}

	if e.view != nil {
		e.view.UpdateView(e, dt)

		return
	}

	vs := e.viewState()
	if vs == e.shownState {
		return
	}

	e.shownState = vs

	switch vs {
	case viewDead:
		e.sprite.Image = e.imgDead
		e.SetZIndex(core.ZCorpse) // client corpses sink behind living bodies too
	case viewWander:
		e.sprite.Image = e.imgIdle
	default:
		e.sprite.Image = e.imgAlert
	}
}

// steer drives the body toward dir (a unit heading, or zero to hold) at speed,
// blended with separation from nearby enemies and the knockback impulse.
func (e *Enemy) steer(dir engine.Vector2, speed float64) {
	s := separation(e).Scale(separationWeight).Add(dir)
	e.Velocity = core.Normalize(s).Scale(speed).Add(e.kbVel)
}

// nearestPlayerInRoom returns the closest live player tagged with the enemy's
// own room, or nil. Room-scoped so an enemy never chases a player it can't reach.
func nearestPlayerInRoom(e *Enemy) *player.Player {
	origin := e.Transform().Position

	var best *player.Player

	bestDist := math.MaxFloat64

	players := core.Collect(core.Root(e), func(p *player.Player) bool { return !p.IsDead() })
	for _, p := range players {
		if p.Room() != e.room {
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
	enemies := core.Collect(core.Root(e), func(o *Enemy) bool { return !o.IsDead() })

	pos := e.Transform().Position

	var push engine.Vector2

	for _, o := range enemies {
		if o == e {
			continue
		}

		away := pos.Sub(o.Transform().Position)

		dist := away.Length()
		if dist > 0 && dist < separationRadius {
			push = push.Add(core.Normalize(away).Scale(1 - dist/separationRadius))
		}
	}

	return push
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
