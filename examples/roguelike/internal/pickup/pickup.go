// Package pickup holds collectible ground items -- hearts (heal) and coins
// (collected, currently a no-op). A Kind is stats + colour + collect
// eligibility + effect, data-driven like enemy.Kind: a new item is a Kind
// value, not new code. Drop is a free function so any entity that can die or
// break (enemies, later a breakable barrel) can spawn a scatter of items
// without this package knowing about the source.
package pickup

import (
	"embed"
	"image/color"
	"math"
	"math/rand"
	"sort"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

//go:embed assets/*.png
var pickupAssets embed.FS //nolint:gochecknoglobals

// spriteCache memoizes loadScaledSprite's output by asset path. The game loop
// is single-threaded (Update/Draw never run concurrently), so a plain map
// needs no lock.
var spriteCache = map[string]*ebiten.Image{} //nolint:gochecknoglobals

// loadScaledSprite decodes name (once, cached by path) and pre-scales it to
// fit size, so the Sprite (which draws at native resolution) renders it at
// pickup scale and the puddle reflection mirrors the same image. The source
// is scaled to EXACTLY fill the destination (not ceil'd larger): a ceil'd
// buffer leaves a transparent bottom margin, which -- once the sprite is
// bottom-anchored -- floats the item a pixel above its shadow and reflection.
// Returns a closure so a Kind's sprite field stays a plain lazily-called func
// (GPU/headless-safe: AttachSprite never calls it on the server).
func loadScaledSprite(name string) func() *ebiten.Image {
	return func() *ebiten.Image {
		if img, ok := spriteCache[name]; ok {
			return img
		}

		src := engine.MustLoadImage(pickupAssets, name)
		b := src.Bounds()
		scale := float64(size) / float64(max(b.Dx(), b.Dy()))
		dw := int(math.Round(float64(b.Dx()) * scale))
		dh := int(math.Round(float64(b.Dy()) * scale))

		dst := ebiten.NewImage(dw, dh)

		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
		// Independent x/y scale so the art reaches all four edges -- no margin.
		op.GeoM.Scale(float64(dw)/float64(b.Dx()), float64(dh)/float64(b.Dy()))
		dst.DrawImage(src, op)

		spriteCache[name] = dst

		return dst
	}
}

const (
	size = 14 * core.Scale // physical body + sprite, square

	magnetRadius  = 30 * core.Scale // an eligible player closer than this pulls the item in
	collectRadius = 12 * core.Scale // close enough to actually vanish
	magnetSpeed   = 260 * core.Scale

	// shoveRadius/shoveSpeed are the "not solid, just light" reaction to a
	// shover -- the player or any Enemy -- standing on an item it can't (or
	// can't yet) collect: a gentle, steady drift away rather than a hard
	// physics stop, so it never touches the shover's own velocity (see Mask --
	// LayerPlayer/LayerEnemy are never in it). shoveSpeed is the floor (a
	// standing body still nudges it off its feet); momentumDirWeight/
	// SpeedWeight let the shover's own heading and speed bend and strengthen
	// that push, so running through scatters items along the path rather than
	// popping them out uniformly regardless of how they got there.
	shoveRadius         = 16 * core.Scale
	shoveSpeed          = 80 * core.Scale
	momentumDirWeight   = 0.15             // how much the shover's velocity bends the shove direction
	momentumSpeedWeight = 0.6              // extra shove speed per unit of the shover's speed
	shoveMaxSpeed       = 420 * core.Scale // cap so a sprint/knockback/burst can't launch it

	// itemShoveRadius/itemShoveSpeed are the same idea between two pickups:
	// they overlap freely (Mask drops LayerPickup too) but still drift apart
	// instead of stacking. Separate constants from the shover ones so each
	// feel can be tuned on its own.
	itemShoveRadius = 14 * core.Scale
	itemShoveSpeed  = 40 * core.Scale

	maxDrops = 3
	// ponytail: hardcoded odds, promote to a real loot table if drops need tuning
	dropChance  = 0.35
	dropImpulse = 220 * core.Scale // outward pop so a drop doesn't spawn dead-center on its source

	heartHeal = 5

	// squash* tune a mass-spring-damper that drives the sprite's stretch: it
	// chases a target (elongation along the current velocity, magnitude ~
	// speed/squashSpeedRef) rather than playing a canned curve, so slowing
	// down eases the stretch out smoothly while a sudden stop (speed snaps to
	// 0) makes the spring overshoot and wobble on its own -- real physics
	// feedback, not a hand-authored "bounce" animation.
	squashSpeedRef  = magnetSpeed // speed at which stretch reaches squashMax
	squashMax       = 0.35        // stretch/squash amount at squashSpeedRef
	squashStiffness = 220.0
	squashDamping   = 14.0
	squashMinSpeed  = 1.0 // below this, velocity direction is too noisy to steer by
	squashClamp     = 0.6 // hard limit so an underdamped overshoot can't invert the scale

	// heartbeatKick is the squashVel jolt a "beating" Kind (see Kind.
	// HeartbeatInterval) gets every interval -- it feeds the same spring as
	// movement, so a beat while the item is already stretched from motion
	// just adds a wobble on top instead of fighting it.
	heartbeatKick = 3.0
)

// Kind is a data-driven pickup variant. CanCollect is the single mechanism
// gating both the magnet and whether a touching-but-ineligible player instead
// just shoves the item (see Pickup.Update); nil means always collectible.
type Kind struct {
	Tag   string
	Color color.RGBA
	// sprite, when set, supplies the item's art; nil falls back to a flat
	// Color square. Loaded lazily (GPU/headless-safe) so a Kind stays a plain
	// value built at init.
	sprite     func() *ebiten.Image
	CanCollect func(*player.Player) bool
	OnCollect  func(*player.Player)

	// SquashStiffness/SquashDamping/SquashMax override the stretch spring's
	// feel (see the squash* constants) for this kind specifically; zero means
	// "use the default", so existing Kinds need no changes to opt in.
	SquashStiffness float64
	SquashDamping   float64
	SquashMax       float64

	// HeartbeatInterval, when > 0, kicks the same squash spring every that
	// many seconds regardless of velocity -- a "pulse" independent of the
	// motion-driven stretch. Zero (the default) means no beat.
	HeartbeatInterval float64
}

func (k Kind) canCollect(p *player.Player) bool {
	if k.CanCollect == nil {
		return true
	}

	return k.CanCollect(p)
}

var (
	Heart = Kind{ //nolint:gochecknoglobals
		Tag:               core.KindHeart,
		Color:             color.RGBA{R: 220, G: 40, B: 60, A: 255},
		sprite:            loadScaledSprite("assets/heart.png"),
		CanCollect:        func(p *player.Player) bool { return p.HP < p.Max },
		OnCollect:         func(p *player.Player) { p.Heal(heartHeal) },
		SquashDamping:     4.,
		HeartbeatInterval: 2.0,
	}
	Coin = Kind{ //nolint:gochecknoglobals
		Tag:       core.KindCoin,
		Color:     color.RGBA{R: 235, G: 195, B: 60, A: 255},
		sprite:    loadScaledSprite("assets/coin.png"),
		OnCollect: func(*player.Player) {}, // ponytail: no economy yet, proves the pickup flow
	}
	// Rock never collects (CanCollect always false) -- a test/reference item
	// proving the "shoved, never collected" path independent of any kind's own
	// eligibility rule.
	Rock = Kind{ //nolint:gochecknoglobals
		Tag:        core.KindRock,
		Color:      color.RGBA{R: 140, G: 140, B: 150, A: 255}, // fallback if art fails to load
		sprite:     loadScaledSprite("assets/small_rock.png"),
		CanCollect: func(*player.Player) bool { return false },
		OnCollect:  func(*player.Player) {}, // never called; CanCollect always refuses
		SquashMax:  0.05,
	}

	// dropPool is what Drop picks from (uniformly, duplicates allowed) -- Rock
	// is deliberately excluded, it's a test/reference fixture, not loot.
	dropPool = []Kind{Heart, Coin} //nolint:gochecknoglobals

	// Kinds is every kind that can exist on the wire: the lookup NewNet uses
	// for the client spawn registry.
	Kinds = []Kind{Heart, Coin, Rock} //nolint:gochecknoglobals
)

// MaxLive caps how many pickups may exist in one authoritative scene. Beyond it
// Capper trims the oldest -- both to keep the ground readable and to bound
// replication traffic: a huge pile inflates a joining client's full resync and
// the per-tick keepalive. Tune with playtesting.
const MaxLive = 100

// Capper frees the oldest pickups once more than Max exist, so enemy drops and
// bulk debug spawns (/rocks) alike can't accumulate without bound. One belongs
// in each authoritative scene (server + single-player); it must never run on a
// client, which would free the remote copies it can't re-create.
type Capper struct {
	engine.BaseNode

	Max int
}

// NewCapper builds a pickup capper that keeps at most limit pickups alive.
func NewCapper(limit int) *Capper { return engine.InitNode(&Capper{Max: limit}) }

func (c *Capper) Update(float64) {
	items := core.Collect(core.Root(c), func(*Pickup) bool { return true })
	if len(items) <= c.Max {
		return
	}

	// A server pickup's NetworkID is its monotonic creation id (netID stays 0 on
	// the authoritative side), so the lowest ids are the oldest -- free those.
	sort.Slice(items, func(i, j int) bool {
		return items[i].NetworkID() < items[j].NetworkID()
	})

	for _, it := range items[:len(items)-c.Max] {
		it.QueueFree()
	}
}

// Pickup is a collectible ground item: a kinematic RigidBody (stopped by
// walls only -- never solid to a player or another pickup, see Mask) that
// homes in on an eligible player within a small radius and vanishes on
// contact. It carries no Health of its own -- just NetRole for co-op
// replication -- since nothing can damage it.
type Pickup struct {
	engine.BaseNode
	engine.RigidBody
	core.NetRole

	k      Kind
	sprite *engine.Sprite

	// life mirrors core.Hitbox's Life field: <= 0 (the default) is persistent,
	// a normal gameplay drop that lasts until collected. > 0 counts down and
	// frees the pickup once it runs out -- for debug-spawned items only (see
	// SetLife), so repeated testing can't pile up hundreds of never-collected
	// pickups: every synced entity rides in one UDP datagram per tick
	// (Server.broadcast), and an unbounded pile eventually overflows it,
	// silently dropping that whole tick for every client.
	life float64

	// squash and squashVel are the stretch spring's state -- see the squash*
	// constants and updateSquash. prevPos/hasPrevPos back remoteVelocity,
	// which estimates a networked copy's speed frame-to-frame since it has
	// no RigidBody.Velocity of its own (see ApplyNetworkSnapshot).
	squash     float64
	squashVel  float64
	prevPos    engine.Vector2
	hasPrevPos bool

	// beatTimer counts down to the next Kind.HeartbeatInterval kick (see
	// updateSquash). Phase is seeded from NetworkID, not rand: NetworkID is
	// the one value the server and every client already agree on for a given
	// pickup (see BaseNode.NetworkID), so deriving the phase from it keeps the
	// same heart in sync across every screen without putting anything extra
	// on the wire. beatPhased guards the one-time seed -- a client's copy
	// doesn't get its real NetworkID until just after New returns (see
	// spawnRemote), so seeding in New itself would use the wrong id.
	beatTimer  float64
	beatPhased bool
}

// New builds an authoritative pickup of kind k (server / single-player).
func New(k Kind) *Pickup {
	it := engine.InitNode(&Pickup{k: k})
	it.SetServer()

	it.sprite = core.AttachSprite(it, func() *ebiten.Image {
		if k.sprite != nil {
			return k.sprite()
		}

		return core.SolidImage(size, k.Color)
	})
	it.SetName("Pickup")

	// Anchor the sprite by the bottom edge of the body square (the ground line
	// the shadow and reflection sit on), not its centre. A downscaled sprite
	// shorter than the body would otherwise float centred, leaving a gap beneath
	// it -- visible under the shadow and in the puddle reflection.
	if it.sprite != nil {
		half := float64(it.sprite.Image.Bounds().Dy()) / 2
		it.sprite.Transform().Position = engine.Vector2{Y: float64(size)/2 - half}
	}

	return it
}

// NewNet builds the client-side copy of a pickup of the given kind tag
// (registry constructor): the spawn snapshot seeds its position and the client
// spawn path flips it remote, so it only ever draws. Returns false for an
// unknown tag.
func NewNet(tag string) (*Pickup, bool) {
	for _, k := range Kinds {
		if k.Tag == tag {
			return New(k), true
		}
	}

	return nil, false
}

// Drop spawns 0..maxDrops random pickups at pos with a small outward impulse
// so they scatter instead of stacking, parented to parent (the scene root, so
// world-space math matches the source's own position). Server/SP only --
// there is no client-side call site for this.
func Drop(parent engine.Node, pos engine.Vector2) {
	for range maxDrops {
		if rand.Float64() >= dropChance {
			continue
		}

		k := dropPool[rand.Intn(len(dropPool))]

		it := New(k)
		it.Transform().Position = pos

		angle := rand.Float64() * 2 * math.Pi
		it.Velocity = engine.Vector2{X: math.Cos(angle), Y: math.Sin(angle)}.Scale(dropImpulse)

		parent.QueueAddChild(it)
	}
}

// SetLife arms a countdown after which the pickup frees itself, for
// debug/test spawns (see level's /rocks and /coins) that would otherwise
// accumulate forever -- a normal gameplay drop (Drop) leaves this at its zero
// value and lasts until collected.
func (it *Pickup) SetLife(seconds float64) { it.life = seconds }

func (it *Pickup) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: size / 2, HalfHeight: size / 2}
}

// Shadow sizes the ground shadow from the item's footprint; it centres on the
// origin, which IS the item's ground point (see core/elevation.go).
func (it *Pickup) Shadow() float64 { return size }

func (it *Pickup) EachReflection(emit func(core.Reflection)) {
	if it.sprite == nil {
		return
	}

	emit(core.Reflection{
		Image:     it.sprite.Image,
		Transform: it.sprite.GlobalTransform(),
		Alpha:     it.sprite.Alpha,
	})
}

func (it *Pickup) Layer() uint32 { return core.LayerPickup }

// Mask is walls only: a pickup is never physically solid to a player or to
// another pickup, so neither can slow, block, or get stuck against it. Being
// "shoved" by either (requirement) is handled by hand in Update instead -- a
// light steering velocity, not a physics collision that would fight back on
// the other body.
func (it *Pickup) Mask() uint32 { return core.LayerWall }

func (it *Pickup) Update(dt float64) {
	it.SetZIndex(core.DepthZ(it.Transform().Position.Y))
	it.updateSquash(dt)

	if it.IsRemote() {
		return
	}

	if it.life > 0 {
		it.life -= dt
		if it.life <= 0 {
			it.QueueFree()

			return
		}
	}

	if target := it.nearestCollector(); target != nil {
		to := target.Transform().Position.Sub(it.Transform().Position)
		if to.Length() <= collectRadius {
			it.k.OnCollect(target)
			it.QueueFree()

			return
		}

		it.Velocity = core.Normalize(to).Scale(magnetSpeed)

		return
	}

	// Not (yet) collectible: overlapping a shover (player or enemy) or another
	// pickup gets a light, steady shove instead of the magnet pull -- summed
	// from every source touching it. Blended toward the push (not snapped to
	// it), so an item already coasting on a drop's pop or a shove only slows
	// and bends a little on a glancing brush past another pickup, rather than
	// having its whole momentum overwritten. Steady continuous contact still
	// converges to the same push speed as before; only the transition is soft.
	push := it.shoverPush().Add(it.itemPush())
	it.Velocity = it.Velocity.Scale(core.KnockbackDecay).Add(push.Scale(1 - core.KnockbackDecay))
}

// --- Synchronizable ---------------------------------------------------------

func (it *Pickup) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: it.k.Tag, Pos: it.Transform().Position}
}

func (it *Pickup) ApplyNetworkSnapshot(s engine.Snapshot) { it.Transform().Position = s.Pos }

// updateSquash steps the stretch spring (see the squash* constants) and
// applies it to the sprite as a volume-preserving scale along/across the
// movement axis. Works for both an authoritative pickup (reads RigidBody.
// Velocity directly) and a co-op client's remote copy (which has no Velocity
// of its own -- see remoteVelocity).
func (it *Pickup) updateSquash(dt float64) {
	stiffness := orDefault(it.k.SquashStiffness, squashStiffness)
	damping := orDefault(it.k.SquashDamping, squashDamping)
	maxSquash := orDefault(it.k.SquashMax, squashMax)

	vel := it.Velocity
	if it.IsRemote() {
		vel = it.remoteVelocity(dt)
	}

	target := 0.0

	if speed := vel.Length(); speed > squashMinSpeed {
		target = min(speed/squashSpeedRef, 1) * maxSquash
	}

	if it.k.HeartbeatInterval > 0 {
		if !it.beatPhased {
			// Not rand: every peer stamps this same pickup with the same
			// NetworkID (see BaseNode.NetworkID), so a phase derived from it
			// is identical on the server and every client without syncing
			// anything. core.HashFrac01 scrambles it first -- one death's drop
			// batch hands out consecutive ids, and a plain mod of consecutive
			// integers only alternates between a couple of remainders instead
			// of spreading across the cycle.
			it.beatTimer = core.HashFrac01(uint64(it.NetworkID())) * it.k.HeartbeatInterval
			it.beatPhased = true
		}

		it.beatTimer -= dt
		if it.beatTimer <= 0 {
			it.beatTimer += it.k.HeartbeatInterval
			it.squashVel -= heartbeatKick
		}
	}

	accel := stiffness*(target-it.squash) - damping*it.squashVel
	it.squashVel += accel * dt
	it.squash = core.ClampF(it.squash+it.squashVel*dt, -squashClamp, squashClamp)

	if it.sprite == nil {
		return
	}

	it.sprite.Transform().Scale = engine.Vector2{X: 1 + it.squash, Y: 1 / (1 + it.squash)}

	// Re-seat after the squash: the sprite is centre-pivoted, so a squashed item
	// would otherwise shrink away from the floor and hover over its own shadow.
	// Seating it every frame keeps the item planted and squashing UPWARD, which is
	// what the spring is meant to look like.
	core.SeatSprite(it.sprite, size, 0)
}

// remoteVelocity estimates a networked pickup's speed from how far the
// interpolated position moved since the last frame. ApplyNetworkSnapshot only
// ever writes Position (see NetworkInterpolator.Step, which applies a
// snapshot once per frame), so this is the client-side stand-in for the
// RigidBody.Velocity an authoritative pickup already has.
//
// This is purely a bandwidth call, not a hard limitation: NetworkSnapshot
// could put Velocity in Snapshot.Extra (lerped for free by lerpSnapshot) and
// this whole function would go away. Squash is cosmetic and per-pickup
// traffic already rides in every tick's datagram, so it doesn't earn its own
// wire field yet -- revisit if some other feature needs real velocity on the
// client anyway.
func (it *Pickup) remoteVelocity(dt float64) engine.Vector2 {
	pos := it.Transform().Position

	defer func() { it.prevPos = pos }()

	if !it.hasPrevPos || dt <= 0 {
		it.hasPrevPos = true

		return engine.Vector2{}
	}

	return pos.Sub(it.prevPos).Scale(1 / dt)
}

// orDefault returns v, or def if v is the zero value -- lets a Kind's
// per-item spring fields stay optional (see Kind.SquashStiffness et al).
func orDefault(v, def float64) float64 {
	if v != 0 {
		return v
	}

	return def
}

// shover is anything whose body can shove a pickup by touch: currently the
// player and any Enemy, and automatically any future entity built the same
// way, since Vel comes from engine.RigidBody and IsDead from core.Health --
// both embedded mixins, not per-type code (see kinds.go's Kind/View pattern
// in package enemy for the same idea). Kept minimal and local to this file so
// pickup never needs to import a concrete entity package to find one -- enemy
// already imports pickup for Drop, so the reverse would cycle.
type shover interface {
	engine.Node
	Vel() engine.Vector2
	IsDead() bool
}

// shoverPush returns the shove velocity from the nearest live shover (player
// or enemy) within shoveRadius, or zero. Direction leans toward the shover's
// own heading (a moving body kicks the item along its path, not straight out
// from its centre) and speed scales with how fast it's moving, so a standing
// body only gets the base nudge while a sprinting player or a bursting Rat
// sends it further, capped at shoveMaxSpeed.
func (it *Pickup) shoverPush() engine.Vector2 {
	s, dist := it.nearestShover()
	if s == nil || dist >= shoveRadius {
		return engine.Vector2{}
	}

	away := it.Transform().Position.Sub(s.Transform().Position)
	dir := core.Normalize(away.Add(s.Vel().Scale(momentumDirWeight)))
	speed := min(
		shoveSpeed+s.Vel().Length()*momentumSpeedWeight,
		shoveMaxSpeed,
	)

	return dir.Scale(speed)
}

// itemPush sums a shove velocity away from every other pickup within
// itemShoveRadius, weighted by closeness (mirrors enemy.separation) so a
// crowded cluster spreads out smoothly instead of each item only reacting to
// its single nearest neighbour.
func (it *Pickup) itemPush() engine.Vector2 {
	pos := it.Transform().Position

	var push engine.Vector2

	others := core.Collect(core.Root(it), func(o *Pickup) bool { return o != it })
	for _, o := range others {
		away := pos.Sub(o.Transform().Position)
		if d := away.Length(); d > 0 && d < itemShoveRadius {
			push = push.Add(core.Normalize(away).Scale(1 - d/itemShoveRadius))
		}
	}

	return push.Scale(itemShoveSpeed)
}

// nearestCollector returns the closest live player within magnetRadius that
// this kind's CanCollect accepts, or nil.
func (it *Pickup) nearestCollector() *player.Player {
	p, dist := it.nearestPlayerWhere(func(p *player.Player) bool {
		return !p.IsDead() && it.k.canCollect(p)
	})
	if p == nil || dist > magnetRadius {
		return nil
	}

	return p
}

// nearestShover returns the closest live shover (player or enemy) regardless
// of collect eligibility (for the shove reaction), and its distance, or
// (nil, +Inf) if none are in the tree.
func (it *Pickup) nearestShover() (shover, float64) {
	origin := it.Transform().Position

	var best shover

	bestDist := math.MaxFloat64

	for _, s := range core.Collect(core.Root(it), func(s shover) bool { return !s.IsDead() }) {
		if d := s.Transform().Position.Sub(origin).Length(); d < bestDist {
			bestDist, best = d, s
		}
	}

	return best, bestDist
}

// nearestPlayerWhere returns the closest live player matching keep and its
// distance, or (nil, +Inf) if none match.
func (it *Pickup) nearestPlayerWhere(keep func(*player.Player) bool) (*player.Player, float64) {
	origin := it.Transform().Position

	var best *player.Player

	bestDist := math.MaxFloat64

	for _, p := range core.Collect(core.Root(it), keep) {
		if d := p.Transform().Position.Sub(origin).Length(); d < bestDist {
			bestDist, best = d, p
		}
	}

	return best, bestDist
}
