package player

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// Player visual identity (not gameplay -- stays const).
const (
	playerSize = 24

	blinkHz  = 4.0  // flashes per second while invulnerable
	blinkMin = 0.35 // dimmest opacity during a flash

	doorCooldown = 0.4 // seconds after a transition before doors trigger again
)

// nameCharW is basicfont.Face7x13's advance, used to roughly center the overhead
// name (the font is fixed-width, so len*advance is exact enough).
const nameCharW = 7

var (
	playerColor = color.RGBA{R: 80, G: 180, B: 255, A: 255} //nolint:gochecknoglobals // you
	peerColor   = color.RGBA{
		R: 120,
		G: 230,
		B: 140,
		A: 255,
	} //nolint:gochecknoglobals // co-op teammates
	nameColor = color.RGBA{
		R: 235,
		G: 235,
		B: 245,
		A: 255,
	} //nolint:gochecknoglobals // overhead name
)

// Player is a kinematic top-down actor: it embeds RigidBody so PhysicsWorld
// moves it by velocity and stops it at walls, CollisionState (drives PvP
// knockback via swing hitboxes), Health, and core.NetRole. It is
// Synchronizable: the server (auth) simulates it from network input; the client
// renders it, driven by prediction (the one you control) or interpolation
// (teammates).
type Player struct {
	engine.BaseNode
	engine.RigidBody
	engine.CollisionState
	core.Health
	core.NetRole

	Stats Stats // mutable combat/movement profile (upgrades mutate this)

	username string // display name (random for now; the wire/chat use it, not the id)
	showName bool   // draw the name above the body (remote teammates only, not you)

	fsm      core.Machine[*Player]
	facing   engine.Vector2 // unit aim direction; defaults to right
	kbVel    engine.Vector2 // decaying knockback impulse, added on top of input
	attackCD float64
	sprite   *engine.Sprite // kept to flash opacity during i-frames

	room   engine.Node // which room the player is in (drives the camera); world.*Room
	doorCD float64     // cooldown after a transition, so doors don't immediately re-fire

	// inputFn supplies the controller's intent each tick -- keyboard locally, the
	// wire on the server -- so the FSM is input-source agnostic. appliedSeq echoes
	// the last input seq for client reconciliation.
	inputFn    func() (dir engine.Vector2, attack bool, seq uint64)
	appliedSeq uint64

	// atkSeq increments on every swing; it crosses the wire so clients can spawn
	// the matching visual swing (lastAtk is the client's edge-detector).
	atkSeq  uint64
	lastAtk uint64
}

func New() *Player {
	p := engine.InitNode(&Player{
		Stats:    DefaultStats,
		Health:   core.NewHealth(DefaultStats.MaxHP),
		username: randomUsername(),
		facing:   engine.Vector2{X: 1},
		inputFn:  keyboardInput,
	})
	p.SetServer() // authoritative (server / single-player); NewNet flips to remote

	if !core.Headless {
		p.sprite = engine.NewSprite(core.SolidImage(playerSize, playerColor))
		p.AddChild(p.sprite)
	}

	p.fsm.Start(p, statePlayerAlive)
	p.SetName("Player")

	return p
}

// NewNet builds a client-side player driven by the network (remote): position
// comes from prediction (the one you control) or interpolation (teammates),
// never local simulation. local picks the colour.
func NewNet(local bool) *Player {
	p := New()
	p.NetRole = core.NetRole{} // remote: zero value

	if local {
		p.SetName("You")
	} else {
		p.SetName("Peer")
		p.recolor(peerColor)
		p.showName = true // teammates show their name overhead; you don't
	}

	return p
}

// SetInput points the controller at a custom intent source (the server feeds
// network input here). Server-side only.
func (p *Player) SetInput(fn func() (engine.Vector2, bool, uint64)) { p.inputFn = fn }

// Username is the player's display name, used by the chat/log instead of the
// node id. Random for now; client-side selection comes later.
func (p *Player) Username() string { return p.username }

// SetUsername sets the display name (the client applies a teammate's synced name
// from snapshots).
func (p *Player) SetUsername(name string) { p.username = name }

func (p *Player) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: playerSize / 2, HalfHeight: playerSize / 2}
}

// Layer/Mask drop to 0 once dead so the corpse leaves collision entirely --
// enemies (whose mask includes LayerPlayer) then pass straight through it.
func (p *Player) Layer() uint32 {
	if p.IsDead() {
		return 0
	}

	return core.LayerPlayer
}

func (p *Player) Mask() uint32 {
	if p.IsDead() {
		return 0
	}

	return core.LayerWall // alive: stop at walls, pass through enemies
}

// TakeHit satisfies core.Hittable. Contact damage routes here from Enemy.Update.
func (p *Player) TakeHit(dmg int, knockback engine.Vector2) {
	if p.Hurt(dmg, p.Stats.IFrames) {
		p.kbVel = knockback
	}
}

// Shove satisfies core.Shovable: a knockback impulse with no damage and no
// i-frames -- the player-vs-player hit in co-op. You can knock a teammate around
// but not hurt them. (Skipping i-frames also means it never shields them from an
// enemy.)
func (p *Player) Shove(impulse engine.Vector2) { p.kbVel = impulse }

func (p *Player) Update(dt float64) {
	if p.IsServer() {
		p.fsm.Tick(p, dt) // simulate (server / single-player)

		return
	}

	// Client render: position is driven externally (prediction/interpolation);
	// here we only reflect synced state -- blink during i-frames, sink to the
	// corpse layer on death. Tick the i-frame timer down locally so the blink
	// phase advances (ApplyNetHealth re-arms it from the server's on/off state).
	p.TickInvuln(dt)
	p.updateBlink()

	if p.IsDead() {
		p.SetZIndex(core.ZCorpse)
	}
}

// --- Room tracking ----------------------------------------------------------

// Room returns the room the player is currently in (a world.*Room, opaque here),
// or nil. Compared by identity for enemy targeting and read for the camera clamp.
func (p *Player) Room() engine.Node { return p.room }

// SetRoom tags the player's current room (floor setup / client roomTracker).
func (p *Player) SetRoom(room engine.Node) { p.room = room }

// CanUseDoor reports whether the door cooldown has elapsed (set on each
// transition so you don't bounce back through the room you just entered).
func (p *Player) CanUseDoor() bool { return p.doorCD <= 0 }

// EnterRoom moves the player into room at the given local entry point and starts
// the door cooldown. Called by Door when the player walks into it.
func (p *Player) EnterRoom(room engine.Node, entryLocal engine.Vector2) {
	p.room = room
	p.Transform().Position = room.Transform().Position.Add(entryLocal)
	p.kbVel = engine.Vector2{}
	p.doorCD = doorCooldown
}

// --- Synchronizable ---------------------------------------------------------

func (p *Player) NetworkSnapshot() engine.Snapshot {
	st := 0.0
	if p.Invulnerable() {
		st = 1
	}

	hp := max(p.HP, 0)

	return engine.Snapshot{
		Kind: core.KindPlayer,
		Pos:  p.Transform().Position,
		Extra: map[string]float64{
			"ack":   float64(p.appliedSeq),
			"hp":    float64(hp),
			"state": st,
			"fx":    p.facing.X,
			"fy":    p.facing.Y,
			"atk":   float64(p.atkSeq),
		},
		Strings: map[string]string{"name": p.username},
	}
}

// ApplyNetworkSnapshot drives a remote teammate from interpolated snapshots. The
// local player skips this (its position is predicted); see ApplyNetHealth.
func (p *Player) ApplyNetworkSnapshot(s engine.Snapshot) {
	p.Transform().Position = s.Pos
	p.ApplyNetHealth(int(s.Extra["hp"]), s.Extra["state"] > 0.5)
}

// ApplyNetHealth syncs HP and the i-frame (blink) state from the server, so the
// HUD and blink read true without simulating combat on the client. Used for the
// local player, whose position comes from prediction, not interpolation.
func (p *Player) ApplyNetHealth(hp int, invuln bool) {
	p.HP = hp

	if invuln {
		// Rising edge of an i-frame window: arm the countdown. While it's already
		// counting ArmInvuln leaves it alone, so Update can tick it down locally
		// and the blink phase advances (the server only tells us on/off).
		p.ArmInvuln(p.Stats.IFrames)
	} else {
		p.ClearInvuln()
	}
}

// ClientControl drives the local player's aim and swing on the client: same rule
// as the server's playerAlive, run locally so your own swing is immediate and
// rides your body (remote -> the spawned hitbox is visual only). Movement itself
// is handled by prediction, not here.
func (p *Player) ClientControl(dir engine.Vector2, attack bool, dt float64) {
	if dir != (engine.Vector2{}) {
		p.facing = dir
	}

	if p.attackCD > 0 {
		p.attackCD -= dt
	}

	if p.attackCD <= 0 && attack {
		p.attack()
	}
}

// ClientApplySwing spawns a teammate's visual swing when the server's attack
// counter advances (edge-detected, so a repeated snapshot doesn't re-swing).
func (p *Player) ClientApplySwing(atk uint64, facing engine.Vector2) {
	if atk == p.lastAtk {
		return
	}

	p.lastAtk = atk

	if atk == 0 {
		return // no swing has happened yet
	}

	p.facing = facing
	p.attack()
}

// Draw renders the player's name above the body for remote teammates (not you).
// GlobalTransform is screen space during the camera's DrawTree, so its position
// is the on-screen body center and its scale carries the zoom; the text itself
// stays a fixed readable size, floating a fixed gap above the (scaled) body.
func (p *Player) Draw(screen *ebiten.Image) {
	if !p.showName || p.username == "" {
		return
	}

	gt := p.GlobalTransform()
	width := float64(len(p.username) * nameCharW)
	topOfBody := gt.Position.Y - (playerSize/2)*gt.Scale.Y

	engine.DrawText(screen, p.username, engine.TextOptions{
		X:     gt.Position.X - width/2,
		Y:     topOfBody - 16, // ~one line above the head
		Color: nameColor,
	})
}

func (p *Player) recolor(c color.RGBA) {
	if p.sprite == nil {
		return
	}

	p.sprite.Image = core.SolidImage(playerSize, c)
}

// Player states. Singletons; per-player data lives on the Player.
var (
	statePlayerAlive core.State[*Player] = playerAlive{} //nolint:gochecknoglobals
	statePlayerDead  core.State[*Player] = playerDead{}  //nolint:gochecknoglobals
)

// playerAlive runs the normal controller: i-frames, movement, attack.
type playerAlive struct{}

func (playerAlive) Enter(*Player) {}

func (playerAlive) Update(p *Player, dt float64) core.State[*Player] {
	if p.IsDead() {
		return statePlayerDead
	}

	p.TickInvuln(dt)
	p.updateBlink()

	if p.attackCD > 0 {
		p.attackCD -= dt
	}

	if p.doorCD > 0 {
		p.doorCD -= dt
	}

	dir, attack, seq := p.inputFn()
	p.appliedSeq = seq

	if dir != (engine.Vector2{}) {
		p.facing = dir
	}

	p.kbVel = p.kbVel.Scale(core.KnockbackDecay)
	p.Velocity = dir.Scale(p.Stats.Speed).Add(p.kbVel)

	if p.attackCD <= 0 && attack {
		p.attack()
	}

	return statePlayerAlive
}

// playerDead freezes the corpse: no input, full opacity, zero velocity. The
// pass-through (Layer/Mask -> 0) is keyed off IsDead, so it holds here too.
type playerDead struct{}

func (playerDead) Enter(p *Player) {
	p.Velocity = engine.Vector2{}
	p.kbVel = engine.Vector2{}
	p.ClearInvuln() // a corpse isn't invulnerable -- otherwise i-frames stick on
	// forever (this state never ticks them down) and the synced "invuln" flag
	// keeps the client blinking.

	if p.sprite != nil {
		p.sprite.Alpha = 1
	}

	p.SetZIndex(core.ZCorpse) // corpse renders behind living entities
}

func (playerDead) Update(*Player, float64) core.State[*Player] { return statePlayerDead }

// attack spawns a Hitbox parented to the player, so the swing rides the player's
// transform and tracks them while moving. The offset is local (in the player's
// frame), pointing in the facing direction at spawn. Queued, not added
// immediately, to avoid mutating the children slice mid-traversal.
func (p *Player) attack() {
	p.attackCD = p.Stats.AttackCD
	p.atkSeq++ // tells clients to spawn the matching visual swing

	// Server swing resolves hits; a client swing is visual only.
	hb := core.NewHitbox(
		p.Stats.AttackDamage,
		p.facing.Scale(p.Stats.HitKnockback),
		p,
		p.IsServer(),
	)
	hb.Transform().Position = p.facing.Scale(p.Stats.AttackReach)

	p.QueueAddChild(hb)
}

// updateBlink flashes the player's sprite opacity while i-frames are active, then
// restores full opacity once they expire. Phase is driven by time elapsed into
// the window, so the blink rate is steady regardless of frame rate.
func (p *Player) updateBlink() {
	if p.sprite == nil {
		return
	}

	if !p.Invulnerable() {
		p.sprite.Alpha = 1

		return
	}

	elapsed := p.Stats.IFrames - p.InvulnLeft()
	wave := 0.5 * (1 + math.Sin(elapsed*blinkHz*2*math.Pi))
	p.sprite.Alpha = blinkMin + (1-blinkMin)*wave
}
