package core

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Melee tuning shared by every swing. One place so the feel is adjustable
// without hunting through entity code.
const (
	attackW, attackH = 44.0, 44.0 // swing area
	hitboxLife       = 0.15       // seconds the swing stays active
	KnockbackDecay   = 0.85       // per-frame decay of a knockback impulse
)

// Hitbox is a short-lived swing area: a Collidable (so CollisionWorld reports
// overlaps) that is deliberately NOT a RigidBody, so PhysicsWorld never pushes
// anything with it. It damages each target once -- JustEntered fires only on the
// frame an overlap begins -- then frees itself.
//
// It carries no concrete-type knowledge: a target that is Shovable is shoved
// (co-op PvP, no damage), otherwise a Hittable is damaged.
type Hitbox struct {
	engine.BaseNode
	engine.CollisionState
	NetRole // server resolves hits; a remote copy is drawn-only

	dmg   int
	kb    engine.Vector2 // knockback impulse handed to whatever it hits
	life  float64
	owner engine.Node // the wielder, excluded so a swing can't hit itself
}

// NewHitbox builds a swing owned by owner. server=true makes it authoritative
// (resolves hits); a client visual swing passes false and stays out of the
// collision world entirely.
func NewHitbox(dmg int, knockback engine.Vector2, owner engine.Node, server bool) *Hitbox {
	h := engine.InitNode(&Hitbox{
		dmg:   dmg,
		kb:    knockback,
		life:  hitboxLife,
		owner: owner,
	})

	if server {
		h.SetServer()
	}

	h.SetName("Hitbox")

	return h
}

func (h *Hitbox) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: attackW / 2, HalfHeight: attackH / 2}
}

// Layer/Mask are live only on the authoritative copy; a client-side swing
// (spawned for the visual) stays out of the collision world entirely.
func (h *Hitbox) Layer() uint32 {
	if h.IsRemote() {
		return 0
	}

	return LayerPlayerHit
}

func (h *Hitbox) Mask() uint32 {
	if h.IsRemote() {
		return 0
	}

	return LayerEnemy | LayerPlayerHurt // damages enemies; shoves teammates (via their torso hurtbox)
}

// Update resolves hits only on the authoritative copy; every copy (server, SP,
// client visual) ticks its own lifetime and frees itself, so the swing isn't a
// networked entity -- each machine spawns it as a child of the swinging player,
// exactly like single-player, so it rides the player's transform.
func (h *Hitbox) Update(dt float64) {
	if h.IsServer() {
		for _, c := range h.JustEntered() {
			// Skip the wielder and, now that swings land on a player's torso
			// hurtbox (a child) rather than the player node itself, the wielder's
			// own hurtbox -- otherwise a swing would shove its owner.
			if c == h.owner || c.Parent() == h.owner {
				continue
			}

			switch t := c.(type) {
			case Shovable: // co-op: knock a teammate back, no damage
				t.Shove(h.kb)
			case Hittable:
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
	// pixel size.
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(-attackW/2, -attackH/2)
	op.GeoM.Scale(gt.Scale.X, gt.Scale.Y)
	op.GeoM.Rotate(gt.Rotation)
	op.GeoM.Translate(gt.Position.X, gt.Position.Y)
	screen.DrawImage(img, op)
}

// hitboxImage lazily builds the one translucent swing sprite, shared by every
// Hitbox. Lazy (not a package-init var) so the ebiten image is created at draw
// time, after the game loop is up -- and so headless tests that never draw never
// touch ebiten.
//
// ponytail: one flat yellow rect, no animation. Swap for a swing arc sprite when
// art exists.
var hbImg *ebiten.Image //nolint:gochecknoglobals

func hitboxImage() *ebiten.Image {
	if hbImg == nil {
		hbImg = ebiten.NewImage(int(attackW), int(attackH))
		hbImg.Fill(color.RGBA{R: 255, G: 230, B: 60, A: 90})
	}

	return hbImg
}
