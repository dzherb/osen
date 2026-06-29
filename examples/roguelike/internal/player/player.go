package player

import (
	"embed"
	"image/color"
	"math"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// Player visual identity (not gameplay -- stays const). The art is a tall
// side-view character drawn top-down (Stardew/Isaac style): the player node's
// origin is its FEET, the sprite is a child scaled down and shifted up so the
// feet land on that origin, and the "solid" collision is a short box at the feet
// -- not the whole body.
const (
	artH = 310.0 // source sprite height (all frames are 114x310)

	spriteH     = 64.0           // on-screen height of the drawn character
	spriteScale = spriteH / artH // ~0.21

	// Feet collision: roughly the body's width, short in height. The node origin
	// is the centre of this box.
	footprintW = 24.0
	footprintH = 14.0

	// The sprite is centre-pivoted, so shift it up by half its height (minus half
	// the feet box) to seat the feet on the origin.
	spriteYOffset = -(spriteH/2 - footprintH/2)

	// Torso hurtbox: where shots land and enemies aim. A tall box anchored at the
	// feet (origin) and rising to the chest -- so a ground-level shot still grazes
	// its base while it covers the body, and its centre (where enemies aim) is the
	// lower torso, only mildly raised so ground enemies still reach it. Everything
	// lives on the one ground plane (world Y), so the box can't float off it.
	hurtW       = 22.0
	hurtH       = 44.0
	hurtOffsetY = -hurtH / 2 // box bottom sits on the feet origin; centre at the waist

	walkFPS     = 8.0  // walk-cycle frames per second
	walkMoveEps = 0.4  // per-frame position delta (world px) that counts as moving
	walkCoyote  = 0.12 // seconds "moving" sticks after the last advance (bridges the
	// gaps between a predicted player's sparse knockback jumps, ~tick rate, and
	// keeps an ordinary walk from stuttering on a sub-threshold frame).

	blinkHz  = 4.0  // flashes per second while invulnerable
	blinkMin = 0.35 // dimmest opacity during a flash

	doorCooldown = 0.4 // seconds after a transition before doors trigger again
)

// nameCharW is basicfont.Face7x13's advance, used to roughly center the overhead
// name (the font is fixed-width, so len*advance is exact enough).
const nameCharW = 7

var nameColor = color.RGBA{ //nolint:gochecknoglobals // overhead name
	R: 235,
	G: 235,
	B: 245,
	A: 255,
}

//go:embed assets/*.png
var playerAssets embed.FS //nolint:gochecknoglobals

// facing4 buckets a facing vector into one of the four art directions.
type facing4 int

const (
	faceDown facing4 = iota
	faceUp
	faceLeft
	faceRight
)

// walkSeq is the step cycle: idle, step, idle, other-step -- reads as a natural
// two-step walk passing through the neutral pose between strides. Indexes into a
// direction's [idle, walk1, walk2] frame triple.
var walkSeq = [4]int{1, 0, 2, 0} //nolint:gochecknoglobals

// playerFrames are the 12 sprites (4 dirs x idle/walk1/walk2), decoded once and
// shared by every Player. Loaded lazily, only when a sprite is actually built --
// never on the headless server, which makes no sprites and touches no GPU.
var (
	framesOnce   sync.Once                    //nolint:gochecknoglobals
	playerFrames map[facing4][3]*ebiten.Image //nolint:gochecknoglobals
)

func loadPlayerFrames() map[facing4][3]*ebiten.Image {
	framesOnce.Do(func() {
		playerFrames = map[facing4][3]*ebiten.Image{
			faceDown:  loadDir("down"),
			faceUp:    loadDir("up"),
			faceLeft:  loadDir("left"),
			faceRight: loadDir("right"),
		}
	})

	return playerFrames
}

// loadDir decodes a direction's idle/walk1/walk2 frames (e.g. down.png /
// down1.png / down2.png).
func loadDir(name string) [3]*ebiten.Image {
	return [3]*ebiten.Image{
		engine.MustLoadImage(playerAssets, "assets/"+name+".png"),
		engine.MustLoadImage(playerAssets, "assets/"+name+"1.png"),
		engine.MustLoadImage(playerAssets, "assets/"+name+"2.png"),
	}
}

// facingToDir picks the art direction for an aim vector: left/right dominate when
// the horizontal component is larger, else up (negative y) / down.
func facingToDir(v engine.Vector2) facing4 {
	if math.Abs(v.X) >= math.Abs(v.Y) {
		if v.X < 0 {
			return faceLeft
		}

		return faceRight
	}

	if v.Y < 0 {
		return faceUp
	}

	return faceDown
}

// cardinalUnit snaps a facing vector to the unit vector of its art direction, so
// a diagonal aim swings straight along one axis -- matching the 4-direction
// sprites (and a future swing animation) instead of cutting a diagonal.
func cardinalUnit(v engine.Vector2) engine.Vector2 {
	switch facingToDir(v) {
	case faceLeft:
		return engine.Vector2{X: -1}
	case faceRight:
		return engine.Vector2{X: 1}
	case faceUp:
		return engine.Vector2{Y: -1}
	case faceDown:
		return engine.Vector2{Y: 1}
	default:
		return engine.Vector2{Y: 1}
	}
}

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

	username string        // display name (random for now; the wire/chat use it, not the id)
	heroID   core.PlayerID // the persistent hero this player was spawned from (server-side)
	showName bool          // draw the name above the body (remote teammates only, not you)

	fsm      core.Machine[*Player]
	facing   engine.Vector2 // unit aim direction; defaults to right
	kbVel    engine.Vector2 // decaying knockback impulse, added on top of input
	attackCD float64
	sprite   *engine.Sprite // kept to flash opacity (i-frames) and swap walk frames

	// Walk animation: the shared frame table plus this player's cycle position.
	// animPos is last frame's position, so on-screen movement drives walk vs idle;
	// animMove is the coyote timer that keeps it "moving" across sample gaps.
	frames     map[facing4][3]*ebiten.Image
	animPos    engine.Vector2
	animSeeded bool // animPos primed; first frame's spawn jump must not read as walking
	animMove   float64

	// The locally-controlled client player gates its walk on a real reason to move
	// -- held input (ClientControl) or a server-reported knockback (SetKnockback)
	// -- so the prediction settling to the server after you stop doesn't flicker a
	// step. (A wall is handled for free: blocked => no position delta => idle.)
	inputDriven bool
	inputMoving bool
	knockback   bool
	animAcc     float64
	animStep    int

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
		username: RandomUsername(),     // default; AdoptHero clears it for an unnamed new hero
		facing:   engine.Vector2{Y: 1}, // face down (toward camera) until aimed
		inputFn:  keyboardInput,
	})
	p.SetServer() // authoritative (server / single-player); NewNet flips to remote

	p.sprite = core.AttachSprite(p, func() *ebiten.Image {
		p.frames = loadPlayerFrames()

		return p.frames[faceDown][0]
	})

	// Scale the tall art down and seat its feet on the node origin (the feet box).
	if p.sprite != nil {
		st := p.sprite.Transform()
		st.Scale = engine.Vector2{X: spriteScale, Y: spriteScale}
		st.Position = engine.Vector2{Y: spriteYOffset}
	}

	p.AddChild(newHurtbox(p))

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
		p.showName = true // teammates show their name overhead; you don't
	}

	return p
}

// EachReflection implements core.Reflective: the player's current walk frame at
// the sprite's world transform and opacity (so i-frame flashes dim the mirror
// too). No-op on a headless server, which has no sprite.
func (p *Player) EachReflection(emit func(core.Reflection)) {
	if p.sprite == nil {
		return
	}

	emit(core.Reflection{
		Image:     p.sprite.Image,
		Transform: p.sprite.GlobalTransform(),
		Alpha:     p.sprite.Alpha,
	})
}

// Center is the player's visual mid-body in world space (the node origin is the
// feet). The camera frames this so the character sits centred, not its feet.
func (p *Player) Center() engine.Vector2 {
	return p.Transform().Position.Add(engine.Vector2{Y: spriteYOffset})
}

// AimPoint is the torso point enemies target and measure contact against, so
// they home on the body rather than the feet collision box.
func (p *Player) AimPoint() engine.Vector2 {
	return p.Transform().Position.Add(engine.Vector2{Y: hurtOffsetY})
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

// Revive brings a dead player back to full health under the alive controller --
// used when all players are sent back to the city after a wipe. A no-op in
// effect if already alive (it just refills and re-enters the alive state).
func (p *Player) Revive() {
	p.HP = p.Max
	p.ClearInvuln()
	p.kbVel = engine.Vector2{}
	p.fsm.Start(p, statePlayerAlive)
}

// HeroID is the persistent hero this player was spawned from. Set server-side on
// join (see world.AdoptHero); the durable link from a runtime entity to its save
// profile.
func (p *Player) HeroID() core.PlayerID { return p.heroID }

// SetHeroID records which hero this player embodies.
func (p *Player) SetHeroID(id core.PlayerID) { p.heroID = id }

func (p *Player) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: footprintW / 2, HalfHeight: footprintH / 2}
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
		p.kbVel = core.Resist(knockback, p.Stats.Mass)
	}
}

// Shove satisfies core.Shovable: a knockback impulse with no damage and no
// i-frames -- the player-vs-player hit in co-op. You can knock a teammate around
// but not hurt them. (Skipping i-frames also means it never shields them from an
// enemy.)
func (p *Player) Shove(impulse engine.Vector2) { p.kbVel = core.Resist(impulse, p.Stats.Mass) }

func (p *Player) Update(dt float64) {
	if p.IsServer() {
		p.fsm.Tick(p, dt) // simulate (server / single-player)
	} else {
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

	if !p.IsDead() {
		p.SetZIndex(core.DepthZ(p.Transform().Position.Y)) // top-down depth
	}

	p.animate(dt)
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

	kb := 0.0
	if p.kbVel.Length() > 1 { // in knockback: lets the client animate the slide
		kb = 1
	}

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
			"kb":    kb,
		},
		Strings: map[string]string{"name": p.username},
	}
}

// ApplyNetworkSnapshot drives a remote teammate from interpolated snapshots. The
// local player skips this (its position is predicted); see ApplyNetHealth.
func (p *Player) ApplyNetworkSnapshot(s engine.Snapshot) {
	p.Transform().Position = s.Pos

	// Track the synced (interpolated) facing so a walking teammate's sprite turns
	// -- without this the walk animation is stuck in the default direction, since
	// ClientApplySwing only updates facing on an attack.
	if f := (engine.Vector2{X: s.Extra["fx"], Y: s.Extra["fy"]}); f != (engine.Vector2{}) {
		p.facing = f
	}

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
	// Walk animation follows real input, not the predicted position (which a
	// snapshot can rebase after you stop).
	p.inputDriven = true
	p.inputMoving = dir != (engine.Vector2{})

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
	topOfBody := gt.Position.Y - spriteH*gt.Scale.Y // origin is the feet; head ~spriteH up

	engine.DrawText(screen, p.username, engine.TextOptions{
		X:     gt.Position.X - width/2,
		Y:     topOfBody - 16, // ~one line above the head
		Color: nameColor,
	})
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

	// Drive the walk animation off real intent here too (this is the SP / server
	// path -- the co-op client uses ClientControl + SetKnockback). Without it the
	// position-delta fallback keeps cycling frames for the coyote window after you
	// release the key. (Harmless on the headless server: it builds no sprite.)
	p.inputDriven = true
	p.inputMoving = dir != (engine.Vector2{})
	p.knockback = p.kbVel.Length() > 1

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

// SetKnockback flags the local client player as currently being knocked back
// (server-reported), so movingForAnim animates the knockback slide even though
// you aren't holding a direction.
func (p *Player) SetKnockback(v bool) { p.knockback = v }

// InKnockback reports the server-reported knockback flag, so the client can tell
// an input-less-but-moving body (being knocked) from a truly idle one.
func (p *Player) InKnockback() bool { return p.knockback }

// attack spawns a Hitbox parented to the player, so the swing rides the player's
// transform and tracks them while moving. The offset is local (in the player's
// frame), pointing in the facing direction at spawn. Queued, not added
// immediately, to avoid mutating the children slice mid-traversal.
func (p *Player) attack() {
	p.attackCD = p.Stats.AttackCD
	p.atkSeq++ // tells clients to spawn the matching visual swing

	// Swing strictly along one of the four art directions, never a diagonal, so
	// the hitbox lines up with the directional sprite (and a future swing anim).
	aim := cardinalUnit(p.facing)

	// Server swing resolves hits; a client swing is visual only.
	hb := core.NewHitbox(
		p.Stats.AttackDamage,
		aim.Scale(p.Stats.HitKnockback),
		p,
		p.IsServer(),
	)
	// Swing from the torso, not the feet origin: raise the local spawn to the
	// hurtbox height, then reach out along facing. (hb is a child of the player.)
	hb.Transform().Position = engine.Vector2{
		Y: hurtOffsetY,
	}.Add(
		aim.Scale(p.Stats.AttackReach),
	)

	p.QueueAddChild(hb)
}

// animate drives the walk/idle sprite from facing and whether the body actually
// moved this frame (on-screen position delta, so it reads the same for the
// server sim, the predicted local player, and an interpolated teammate). No-op
// on the headless server, which builds no sprite.
func (p *Player) animate(dt float64) {
	if p.sprite == nil {
		return
	}

	set := p.frames[facingToDir(p.facing)]

	if p.IsDead() || !p.movingForAnim(dt) {
		p.animAcc = 0
		p.animStep = 0
		p.sprite.Image = set[0] // idle pose for the current facing

		return
	}

	p.animAcc += dt * walkFPS
	steps := int(p.animAcc)
	p.animAcc -= float64(steps)
	p.animStep = (p.animStep + steps) % len(walkSeq)
	p.sprite.Image = set[walkSeq[p.animStep]]
}

// movingForAnim reports whether the walk cycle should run this frame, off an
// on-screen position delta with a coyote timer -- a frame that advances refreshes
// it, otherwise it bleeds down. The coyote bridges sparse knockback jumps
// (snapshots arrive slower than the render rate) and keeps an ordinary walk from
// stuttering on a sub-threshold frame.
//
// The locally-controlled client player adds a gate: it walks only when there's a
// real reason to (held input or a server-reported knockback). Otherwise the
// prediction sliding to catch up to the server after you stop would read as a
// step and flicker. A wall needs no special case -- blocked means no position
// delta, so moved is already false.
func (p *Player) movingForAnim(dt float64) bool {
	pos := p.Transform().Position
	if !p.animSeeded {
		p.animSeeded = true
		p.animPos = pos // first frame: don't count the spawn placement as a step
	}

	if pos.Sub(p.animPos).Length() > walkMoveEps {
		p.animMove = walkCoyote
	} else {
		p.animMove -= dt
	}

	p.animPos = pos

	moved := p.animMove > 0
	if p.inputDriven {
		return moved && (p.inputMoving || p.knockback)
	}

	return moved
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

// hurtbox is the player's torso hit area: a detect-only Collidable child raised
// onto the body, so enemy shots damage the chest rather than passing over the
// little feet box. It carries no health of its own -- a hit routes straight to
// the owning player. Separate from the player Body because a Collidable has one
// Shape, and the body's is the feet (walls, doors, enemy push-out).
type hurtbox struct {
	engine.BaseNode

	owner *Player
}

func newHurtbox(owner *Player) *hurtbox {
	h := engine.InitNode(&hurtbox{owner: owner})
	h.Transform().Position = engine.Vector2{Y: hurtOffsetY}
	h.SetName("Hurtbox")

	return h
}

func (h *hurtbox) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: hurtW / 2, HalfHeight: hurtH / 2}
}

// Layer drops to 0 with the owner's death, so a corpse stops taking shots --
// mirroring Player.Layer.
func (h *hurtbox) Layer() uint32 {
	if h.owner.IsDead() {
		return 0
	}

	return core.LayerPlayerHurt
}

func (h *hurtbox) Mask() uint32 { return 0 } // detect-only: shots mask it, it masks nothing

// TakeHit forwards a shot's damage to the owning player (core.Hittable).
func (h *hurtbox) TakeHit(dmg int, knockback engine.Vector2) { h.owner.TakeHit(dmg, knockback) }

// Shove forwards a teammate's swing (co-op PvP, no damage) to the owning player
// (core.Shovable), so a melee hit lands on the torso like every other hit.
func (h *hurtbox) Shove(impulse engine.Vector2) { h.owner.Shove(impulse) }
