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
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

//go:embed assets/small_rock.png
var pickupAssets embed.FS //nolint:gochecknoglobals

var (
	rockOnce   sync.Once     //nolint:gochecknoglobals
	rockSprite *ebiten.Image //nolint:gochecknoglobals
)

// loadRockSprite decodes the rock art once and pre-scales it to fit size, so the
// Sprite (which draws at native resolution) renders it at pickup scale and the
// puddle reflection mirrors the same image. The source is scaled to EXACTLY fill
// the destination (not ceil'd larger): a ceil'd buffer leaves a transparent
// bottom margin, which -- once the sprite is bottom-anchored -- floats the rock a
// pixel above its shadow and reflection. Off the headless server only;
// AttachSprite never calls it there.
func loadRockSprite() *ebiten.Image {
	rockOnce.Do(func() {
		src := engine.MustLoadImage(pickupAssets, "assets/small_rock.png")
		b := src.Bounds()
		scale := float64(size) / float64(max(b.Dx(), b.Dy()))
		dw := int(math.Round(float64(b.Dx()) * scale))
		dh := int(math.Round(float64(b.Dy()) * scale))

		rockSprite = ebiten.NewImage(dw, dh)

		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
		// Independent x/y scale so the art reaches all four edges -- no margin.
		op.GeoM.Scale(float64(dw)/float64(b.Dx()), float64(dh)/float64(b.Dy()))
		rockSprite.DrawImage(src, op)
	})

	return rockSprite
}

const (
	size = 14 * core.Scale // physical body + sprite, square

	magnetRadius  = 30 * core.Scale // an eligible player closer than this pulls the item in
	collectRadius = 12 * core.Scale // close enough to actually vanish
	magnetSpeed   = 260 * core.Scale

	// playerShoveRadius/playerShoveSpeed are the "not solid, just light"
	// reaction to a player standing on an item it can't (or can't yet)
	// collect: a gentle, steady drift away rather than a hard physics stop, so
	// it never touches the player's own velocity (see Mask -- LayerPlayer is
	// never in it). playerShoveSpeed is the floor (a standing player still
	// nudges it off their feet); playerMomentumDirWeight/SpeedWeight let the
	// player's own heading and speed bend and strengthen that push, so a
	// player running through scatters items along their path rather than
	// popping them out uniformly regardless of how they got there.
	playerShoveRadius         = 16 * core.Scale
	playerShoveSpeed          = 80 * core.Scale
	playerMomentumDirWeight   = 0.15             // how much player velocity bends the shove direction
	playerMomentumSpeedWeight = 0.6              // extra shove speed per unit of player speed
	playerShoveMaxSpeed       = 420 * core.Scale // cap so a sprint/knockback burst can't launch it

	// itemShoveRadius/itemShoveSpeed are the same idea between two pickups:
	// they overlap freely (Mask drops LayerPickup too) but still drift apart
	// instead of stacking. Separate constants from the player ones so each
	// feel can be tuned on its own.
	itemShoveRadius = 14 * core.Scale
	itemShoveSpeed  = 40 * core.Scale

	maxDrops = 3
	// ponytail: hardcoded odds, promote to a real loot table if drops need tuning
	dropChance  = 0.35
	dropImpulse = 220 * core.Scale // outward pop so a drop doesn't spawn dead-center on its source

	heartHeal = 5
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
}

func (k Kind) canCollect(p *player.Player) bool {
	if k.CanCollect == nil {
		return true
	}

	return k.CanCollect(p)
}

var (
	Heart = Kind{ //nolint:gochecknoglobals
		Tag:        core.KindHeart,
		Color:      color.RGBA{R: 220, G: 40, B: 60, A: 255},
		CanCollect: func(p *player.Player) bool { return p.HP < p.Max },
		OnCollect:  func(p *player.Player) { p.Heal(heartHeal) },
	}
	Coin = Kind{ //nolint:gochecknoglobals
		Tag:       core.KindCoin,
		Color:     color.RGBA{R: 235, G: 195, B: 60, A: 255},
		OnCollect: func(*player.Player) {}, // ponytail: no economy yet, proves the pickup flow
	}
	// Rock never collects (CanCollect always false) -- a test/reference item
	// proving the "shoved, never collected" path independent of any kind's own
	// eligibility rule.
	Rock = Kind{ //nolint:gochecknoglobals
		Tag:        core.KindRock,
		Color:      color.RGBA{R: 140, G: 140, B: 150, A: 255}, // fallback if art fails to load
		sprite:     loadRockSprite,
		CanCollect: func(*player.Player) bool { return false },
		OnCollect:  func(*player.Player) {}, // never called; CanCollect always refuses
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
const MaxLive = 50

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

// Shadow sizes the ground shadow from the item sprite, centred under the feet
// (origin is the sprite centre, so drop half a body).
func (it *Pickup) Shadow() (width, footOffset float64) {
	return size, size / 2
}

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

	// Not (yet) collectible: overlapping a player or another pickup gets a
	// light, steady shove instead of the magnet pull -- summed from every
	// source touching it. Blended toward the push (not snapped to it), so an
	// item already coasting on a drop's pop or a player's shove only slows and
	// bends a little on a glancing brush past another pickup, rather than
	// having its whole momentum overwritten. Steady continuous contact still
	// converges to the same push speed as before; only the transition is soft.
	push := it.playerPush().Add(it.itemPush())
	it.Velocity = it.Velocity.Scale(core.KnockbackDecay).Add(push.Scale(1 - core.KnockbackDecay))
}

// --- Synchronizable ---------------------------------------------------------

func (it *Pickup) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: it.k.Tag, Pos: it.Transform().Position}
}

func (it *Pickup) ApplyNetworkSnapshot(s engine.Snapshot) { it.Transform().Position = s.Pos }

// playerPush returns the shove velocity from the nearest live player within
// playerShoveRadius, or zero. Direction leans toward the player's own heading
// (a moving player kicks the item along its path, not straight out from its
// centre) and speed scales with how fast the player is moving, so a standing
// player only gets the base nudge while a sprinting or knocked-back one sends
// it further, capped at playerShoveMaxSpeed.
func (it *Pickup) playerPush() engine.Vector2 {
	p, dist := it.nearestPlayer()
	if p == nil || dist >= playerShoveRadius {
		return engine.Vector2{}
	}

	away := it.Transform().Position.Sub(p.Transform().Position)
	dir := core.Normalize(away.Add(p.Velocity.Scale(playerMomentumDirWeight)))
	speed := min(
		playerShoveSpeed+p.Velocity.Length()*playerMomentumSpeedWeight,
		playerShoveMaxSpeed,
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

// nearestPlayer returns the closest live player regardless of eligibility (for
// the shove reaction), and its distance.
func (it *Pickup) nearestPlayer() (*player.Player, float64) {
	return it.nearestPlayerWhere(func(p *player.Player) bool { return !p.IsDead() })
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
