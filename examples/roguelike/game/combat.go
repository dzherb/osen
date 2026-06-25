// Package game holds the roguelike's gameplay simulation: entities that run
// under engine.Simulate, so the exact same nodes can later drive an
// authoritative server unchanged (see the project plan, phase 4). This file is
// the shared combat core -- collision layers, Health, the Damageable contract,
// and the melee Hitbox -- the bits every entity package will import once players
// and enemies split into their own packages.
package game

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Collision layers. Detection (CollisionWorld) and push-out (PhysicsWorld)
// share these bits, but Resolve only acts on RigidBody nodes -- so a Hitbox on
// layerPlayerHit is detected against enemies yet never physically pushes them.
const (
	layerWall      uint32 = 1 << 0 // static room borders
	layerPlayer    uint32 = 1 << 1 // player bodies (stop at walls)
	layerEnemy     uint32 = 1 << 2 // enemy bodies (stop at walls)
	layerPlayerHit uint32 = 1 << 3 // a player's swing area (detect-only)
	layerDoor      uint32 = 1 << 4 // room-transition trigger (detect-only, player-only)
	layerEnemyShot uint32 = 1 << 5 // enemy projectile (hits players and walls)
)

// Draw layering. Entities (player, enemies) live at scene level so z-index
// orders them together: rooms (environment) draw first, then corpses, then
// living bodies on top. Corpses must outrank the room subtree, so zRoom < zCorpse.
const (
	zRoom   = -10 // room environment subtree (floor/walls/doors): behind entities
	zCorpse = -5  // dead bodies: behind living entities, above the environment
)

// Melee tuning. One place so the feel is adjustable without hunting through
// entity code.
const (
	attackW, attackH = 44.0, 44.0 // swing area
	hitboxLife       = 0.15       // seconds the swing stays active
	knockbackDecay   = 0.85       // per-frame decay of a knockback impulse
)

// Damageable is anything a hit can land on. Entities talk through this
// interface, never through concrete *Player/*Enemy types -- that is what keeps
// the future package split (game/enemy, game/player) free of import cycles.
type Damageable interface {
	engine.Node
	TakeHit(dmg int, knockback engine.Vector2)
}

// Health is an embeddable mixin (like engine.CollisionState): HP plus an
// i-frame timer so repeated contact can't drain a target every frame. The
// entity owning it decides what a hit does (knockback, death) in its TakeHit.
type Health struct {
	HP, Max int

	invuln float64 // seconds of invulnerability remaining
}

func NewHealth(maxHP int) Health { return Health{HP: maxHP, Max: maxHP} }

func (h *Health) IsDead() bool { return h.HP <= 0 }

// Invulnerable reports whether i-frames are currently active (a recent hit).
func (h *Health) Invulnerable() bool { return h.invuln > 0 }

// Hurt applies dmg unless still in i-frames (or already dead) and opens a fresh
// invulnerability window. Returns whether the hit actually landed, so callers
// only apply knockback/effects on a real hit.
func (h *Health) Hurt(dmg int, iframes float64) bool {
	if h.invuln > 0 || h.IsDead() {
		return false
	}

	h.HP -= dmg
	h.invuln = iframes

	return true
}

// tickInvuln counts down the i-frame window; call it from the owner's Update.
func (h *Health) tickInvuln(dt float64) {
	if h.invuln > 0 {
		h.invuln -= dt
	}
}

// Hitbox is a short-lived swing area: a Collidable (so CollisionWorld reports
// overlaps) that is deliberately NOT a RigidBody, so PhysicsWorld never pushes
// anything with it. It damages each target once -- JustEntered fires only on
// the frame an overlap begins -- then frees itself.
type Hitbox struct {
	engine.BaseNode
	engine.CollisionState

	Sh    engine.Shape
	dmg   int
	kb    engine.Vector2 // knockback impulse handed to whatever it hits
	life  float64
	owner engine.Node      // the wielder, excluded so a swing can't hit itself
	auth  engine.Authority // server resolves hits; the client copy is just drawn
}

func NewHitbox(dmg int, knockback engine.Vector2) *Hitbox {
	h := engine.InitNode(&Hitbox{
		Sh:   engine.RectShape{HalfWidth: attackW / 2, HalfHeight: attackH / 2},
		dmg:  dmg,
		kb:   knockback,
		life: hitboxLife,
		auth: engine.AuthorityServer,
	})
	h.SetName("Hitbox")

	return h
}

func (h *Hitbox) Shape() engine.Shape { return h.Sh }

// Layer/Mask are live only on the authoritative copy; a client-side swing
// (spawned for the visual) stays out of the collision world entirely.
func (h *Hitbox) Layer() uint32 {
	if h.auth == engine.AuthorityRemote {
		return 0
	}

	return layerPlayerHit
}

func (h *Hitbox) Mask() uint32 {
	if h.auth == engine.AuthorityRemote {
		return 0
	}

	return layerEnemy | layerPlayer // damages enemies; shoves teammates
}

// Update resolves hits only on the authoritative copy; every copy (server, SP,
// client visual) ticks its own lifetime and frees itself, so the swing isn't a
// networked entity -- each machine spawns it as a child of the swinging player,
// exactly like single-player, so it rides the player's transform.
func (h *Hitbox) Update(dt float64) {
	if h.auth == engine.AuthorityServer {
		for _, c := range h.JustEntered() {
			if c == h.owner {
				continue
			}

			switch t := c.(type) {
			case *Player: // co-op: knock a teammate back, no damage
				t.Shove(h.kb)
			case Damageable:
				t.TakeHit(h.dmg, h.kb)
			}
		}
	}

	h.life -= dt
	if h.life <= 0 {
		h.QueueFree()
	}
}

func (h *Hitbox) Draw(screen *ebiten.Image) {
	img := hitboxImage()
	gt := h.GlobalTransform()

	// Match Sprite.Draw: center pivot, then the node's full world transform.
	// During a camera DrawTree that transform carries the zoom (scale) and
	// rotation, so the swing scales with the view instead of being a fixed
	// pixel size. (The old code only translated, hence the fixed-size bug.)
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(-attackW/2, -attackH/2)
	op.GeoM.Scale(gt.Scale.X, gt.Scale.Y)
	op.GeoM.Rotate(gt.Rotation)
	op.GeoM.Translate(gt.Position.X, gt.Position.Y)
	screen.DrawImage(img, op)
}

// hitboxImage lazily builds the one translucent swing sprite, shared by every
// Hitbox. Lazy (not a package-init var) so the ebiten image is created at draw
// time, after the game loop is up -- and so headless tests that never draw
// never touch ebiten.
//
// ponytail: one flat yellow rect, no animation. Swap for a swing arc sprite
// when art exists.
var hbImg *ebiten.Image

func hitboxImage() *ebiten.Image {
	if hbImg == nil {
		hbImg = ebiten.NewImage(int(attackW), int(attackH))
		hbImg.Fill(color.RGBA{R: 255, G: 230, B: 60, A: 90})
	}

	return hbImg
}

// normalize returns v scaled to unit length, or zero for the zero vector.
func normalize(v engine.Vector2) engine.Vector2 {
	l := v.Length()
	if l == 0 {
		return engine.Vector2{}
	}

	return v.Scale(1 / l)
}
