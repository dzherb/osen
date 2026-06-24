package game

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Player tuning.
const (
	playerMaxHP   = 15
	playerSpeed   = 170
	playerIFrames = 1 // invulnerability after taking a hit
	attackDamage  = 3
	attackReach   = 26  // how far ahead of the player the swing spawns
	attackCD      = 0.3 // seconds between swings
	hitKnockback  = 320 // impulse magnitude applied to whatever a swing hits
	playerSize    = 24

	blinkHz  = 4.0  // flashes per second while invulnerable
	blinkMin = 0.35 // dimmest opacity during a flash

	doorCooldown = 0.4 // seconds after a transition before doors trigger again
)

// Player is a kinematic top-down actor: it embeds RigidBody so PhysicsWorld
// moves it by velocity and stops it at walls, CollisionState (unused yet, kept
// for parity with how bodies are built), and Health. It is net-shaped already
// -- all gameplay state is plain fields, so phase 4 adds Synchronizable methods
// without touching this logic.
type Player struct {
	engine.BaseNode
	engine.RigidBody
	engine.CollisionState
	Health

	fsm      Machine[*Player]
	facing   engine.Vector2 // unit aim direction; defaults to right
	kbVel    engine.Vector2 // decaying knockback impulse, added on top of input
	attackCD float64
	sprite   *engine.Sprite // kept to flash opacity during i-frames

	room   *Room   // which room the player is currently in (drives the camera)
	doorCD float64 // cooldown after a transition, so doors don't immediately re-fire
}

func NewPlayer() *Player {
	p := engine.InitNode(&Player{
		Health: NewHealth(playerMaxHP),
		facing: engine.Vector2{X: 1},
	})

	img := ebiten.NewImage(playerSize, playerSize)
	img.Fill(color.RGBA{R: 80, G: 180, B: 255, A: 255})
	p.sprite = engine.NewSprite(img)
	p.AddChild(p.sprite)

	p.fsm.Start(p, statePlayerAlive)
	p.SetName("Player")

	return p
}

func (p *Player) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: playerSize / 2, HalfHeight: playerSize / 2}
}

// Layer/Mask drop to 0 once dead so the corpse leaves collision entirely --
// enemies (whose mask includes layerPlayer) then pass straight through it.
func (p *Player) Layer() uint32 {
	if p.IsDead() {
		return 0
	}

	return layerPlayer
}

func (p *Player) Mask() uint32 {
	if p.IsDead() {
		return 0
	}

	return layerWall // alive: stop at walls, pass through enemies
}

// TakeHit satisfies Damageable. Contact damage routes here from Enemy.Update.
func (p *Player) TakeHit(dmg int, knockback engine.Vector2) {
	if p.Hurt(dmg, playerIFrames) {
		p.kbVel = knockback
	}
}

func (p *Player) Update(dt float64) { p.fsm.Tick(p, dt) }

// canUseDoor reports whether the door cooldown has elapsed (set on each
// transition so you don't bounce back through the room you just entered).
func (p *Player) canUseDoor() bool { return p.doorCD <= 0 }

// enterRoom moves the player into room at the given local entry point and starts
// the door cooldown. Called by Door when the player walks into it.
func (p *Player) enterRoom(room *Room, entryLocal engine.Vector2) {
	p.room = room
	p.Transform().Position = room.Transform().Position.Add(entryLocal)
	p.kbVel = engine.Vector2{}
	p.doorCD = doorCooldown
}

// Player states. Singletons; per-player data lives on the Player.
var (
	statePlayerAlive State[*Player] = playerAlive{}
	statePlayerDead  State[*Player] = playerDead{}
)

// playerAlive runs the normal controller: i-frames, movement, attack.
type playerAlive struct{}

func (playerAlive) Enter(*Player) {}

func (playerAlive) Update(p *Player, dt float64) State[*Player] {
	if p.IsDead() {
		return statePlayerDead
	}

	p.tickInvuln(dt)
	p.updateBlink()

	if p.attackCD > 0 {
		p.attackCD -= dt
	}

	if p.doorCD > 0 {
		p.doorCD -= dt
	}

	dir := inputDir()
	if dir != (engine.Vector2{}) {
		p.facing = dir
	}

	p.kbVel = p.kbVel.Scale(knockbackDecay)
	p.Velocity = dir.Scale(playerSpeed).Add(p.kbVel)

	if p.attackCD <= 0 && engine.IsActionJustPressed("attack") {
		p.attack()
	}

	return statePlayerAlive
}

// playerDead freezes the corpse: no input, full opacity, zero velocity. The
// pass-through (Layer/Mask -> 0) is keyed off IsDead, so it holds here too.
type playerDead struct{}

func (playerDead) Enter(p *Player) {
	p.Velocity = engine.Vector2{}
	p.sprite.Alpha = 1
	p.SetZIndex(zCorpse) // corpse renders behind living entities
}

func (playerDead) Update(*Player, float64) State[*Player] { return statePlayerDead }

// attack spawns a Hitbox parented to the player, so the swing rides the
// player's transform and tracks them while moving. The offset is local (in the
// player's frame), pointing in the facing direction at spawn. Queued, not added
// immediately, to avoid mutating the children slice mid-traversal.
func (p *Player) attack() {
	p.attackCD = attackCD

	hb := NewHitbox(attackDamage, p.facing.Scale(hitKnockback))
	hb.Transform().Position = p.facing.Scale(attackReach)

	p.QueueAddChild(hb)
}

// updateBlink flashes the player's sprite opacity while i-frames are active,
// then restores full opacity once they expire. Phase is driven by time elapsed
// into the window, so the blink rate is steady regardless of frame rate.
func (p *Player) updateBlink() {
	if !p.Invulnerable() {
		p.sprite.Alpha = 1

		return
	}

	elapsed := playerIFrames - p.invuln
	wave := 0.5 * (1 + math.Sin(elapsed*blinkHz*2*math.Pi))
	p.sprite.Alpha = blinkMin + (1-blinkMin)*wave
}

// inputDir reads the four movement actions into a normalized direction.
func inputDir() engine.Vector2 {
	var d engine.Vector2

	if engine.IsActionPressed("move_left") {
		d.X -= 1
	}

	if engine.IsActionPressed("move_right") {
		d.X += 1
	}

	if engine.IsActionPressed("move_up") {
		d.Y -= 1
	}

	if engine.IsActionPressed("move_down") {
		d.Y += 1
	}

	return normalize(d)
}

// Heart HUD layout. One heart = hpPerHeart HP; a partial heart shows the unmet
// fraction as grey from the top down. ponytail: plain squares, not heart art.
const (
	hpPerHeart = 10
	heartSize  = 22
	heartGap   = 4
	heartPad   = 8
)

var (
	heartFull  = color.RGBA{R: 220, G: 40, B: 60, A: 255}
	heartEmpty = color.RGBA{R: 70, G: 70, B: 80, A: 255}
)

// HUD draws the player's hearts (top-right) and the controls hint, both in
// screen space (fixed, unaffected by the camera since they use absolute coords).
type HUD struct {
	engine.BaseNode

	player *Player
}

func NewHUD(p *Player) *HUD {
	h := engine.InitNode(&HUD{player: p})
	h.SetName("HUD")

	return h
}

func (h *HUD) Draw(screen *ebiten.Image) {
	drawHearts(screen, h.player.HP, h.player.Max)

	controls := "WASD/arrows: move   J / LMB: attack   Q/E: zoom"
	if h.player.IsDead() {
		controls = "DEAD\n" + controls
	}

	engine.DrawText(screen, controls, engine.TextOptions{X: 8, Y: 8})
}

func drawHearts(screen *ebiten.Image, hp, maxHP int) {
	hearts := (maxHP + hpPerHeart - 1) / hpPerHeart // round up
	if hearts <= 0 {
		return
	}

	totalW := float64(hearts*heartSize + (hearts-1)*heartGap)
	startX := float64(screen.Bounds().Dx()) - heartPad - totalW
	y := float64(heartPad)

	for i := range hearts {
		x := startX + float64(i*(heartSize+heartGap))
		frac := clamp01(float64(hp-i*hpPerHeart) / hpPerHeart)

		fillRect(screen, x, y, heartSize, heartSize, heartEmpty) // grey base
		fh := heartSize * frac                                   // red fills from the bottom up
		fillRect(screen, x, y+heartSize-fh, heartSize, fh, heartFull)
	}
}

// whitePixel is a 1x1 image scaled+tinted into solid rectangles. Lazy so the
// ebiten image is built at draw time, after the game loop is up.
var whitePixel *ebiten.Image

func fillRect(screen *ebiten.Image, x, y, w, h float64, c color.Color) {
	if w <= 0 || h <= 0 {
		return
	}

	if whitePixel == nil {
		whitePixel = ebiten.NewImage(1, 1)
		whitePixel.Fill(color.White)
	}

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(w, h)
	op.GeoM.Translate(x, y)
	op.ColorScale.ScaleWithColor(c)
	screen.DrawImage(whitePixel, op)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}

	if v > 1 {
		return 1
	}

	return v
}
