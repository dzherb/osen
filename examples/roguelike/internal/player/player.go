package player

import (
	"embed"
	"image/color"
	"math"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/colorm"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// Player geometry. The art is a tall side-view character in a top-down world
// (Stardew/Isaac style), so the ground-origin rule in core/elevation.go applies:
// the node's origin is the player's ground point, the sprite is a child seated
// on it by its pivot, and the collision footprint is the flat patch of floor the
// player stands on -- a square, like everything else in this world.
const (
	artH = 310.0 // source sprite height (all frames are 114x310)

	// spriteH is the player's height in WORLD units -- a design choice, decoupled
	// from the art's pixel resolution. spriteScale maps the source art to it, so
	// redrawing the art at a different resolution (artH) needs no world rescale.
	spriteH     = 310.0
	spriteScale = spriteH / artH

	// The art's ground point, in SOURCE PIXELS from the top-left of a frame (see
	// engine.Sprite.Origin) -- a GameMaker-style sprite origin, hardcoded here
	// until the art files can carry their own. The bottom edge would be y=310
	// (feet dead-centre on the node origin); sitting a bit above it sinks the
	// feet slightly INTO the floor and lifts the origin -- and with it the
	// footprint/hurtbox square centred on it -- to the ankles, which is where the
	// F4 overlay wants to see it. Pure feel: nudge originY, nothing else moves.
	originX = 57.0  // 114 wide, centred
	originY = 300.0 // ~22px up from the soles

	// Ground footprint: the square of floor the player occupies, centred on the
	// origin. It is a SQUARE, not the old short "feet" rectangle, because the
	// simulation is a flat top-down world -- Y is north, not up, so there is no
	// reason for the body to be thinner north-south than east-west. This one
	// shape is both the physics body (walls, doors, enemy push-out) and the
	// hurtbox -- they are the same patch of floor, and only the Layer differs.
	footprint = 20.0 * core.Scale

	// swingZ is how high the swing box is DRAWN -- mid-body, where the art wants
	// it. View-only, like every Z: the swing's logic is a flat patch of floor in
	// front of the player's feet, which is what the top-down world can reason
	// about. Nothing here decides what the swing can or can't reach.
	swingZ = 0.35 * spriteH

	walkFPS     = 8.0              // walk-cycle frames per second
	walkMoveEps = 0.4 * core.Scale // per-frame position delta (world px) that counts as moving
	walkCoyote  = 0.12             // seconds "moving" sticks after the last advance (bridges the
	// gaps between a predicted player's sparse knockback jumps, ~tick rate, and
	// keeps an ordinary walk from stuttering on a sub-threshold frame).

	blinkHz  = 4.0  // flashes per second while invulnerable
	blinkMin = 0.35 // dimmest opacity during a flash

	doorCooldown = 0.4 // seconds after a transition before doors trigger again

	// Ghost (the spectator a dead player becomes): a pale, translucent idle pose.
	ghostAlpha  = 0.5 // ghost sprite opacity
	ghostWhiten = 0.6 // fraction the ghost's colour is washed toward white [0,1]

	// Melee swing hitbox: a short-lived square reaching out along the facing from
	// the torso. Size/lifetime are feel; damage/reach/knockback/cooldown are Stats.
	swingW, swingH = 44.0 * core.Scale, 44.0 * core.Scale
	swingLife      = 0.15
)

// spriteOrigin is the art's ground point in image pixels.
func spriteOrigin() engine.Vector2 { return engine.Vector2{X: originX, Y: originY} }

// swingTint is the translucent yellow of the swing hitbox. ponytail: one flat
// rect, no animation -- swap for a swing-arc sprite when art exists.
var swingTint = color.RGBA{R: 255, G: 230, B: 60, A: 90} //nolint:gochecknoglobals

// Torch the player carries: a warm, near-white glow reaching a bit past a
// screen's worth of the dim forest. Only visible under a scene's LightLayer.
var torchColor = color.RGBA{R: 255, G: 210, B: 150, A: 255} //nolint:gochecknoglobals

const (
	// (1-d)^2 falloff has a tighter bright core than the old curve, so the reach
	// is bumped up to keep a torch's worth of lit floor around the player.
	torchRadius = 300.0 * core.Scale
	torchGlow   = 0.1
)

// GhostSpeed is the dead player's free-roam speed -- its own, independent of
// Stats, and a touch quicker than a fresh living player so spectating never drags.
const GhostSpeed = 210 * core.Scale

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

// ghostFrames are the per-direction idle pose washed toward white -- the ghost's
// placeholder look (until a dedicated sprite exists); transparency is applied at
// draw via Sprite.Alpha. Baked once from the walk frames, off the headless server.
var (
	ghostOnce   sync.Once                 //nolint:gochecknoglobals
	ghostFrames map[facing4]*ebiten.Image //nolint:gochecknoglobals
)

func loadGhostFrames() map[facing4]*ebiten.Image {
	ghostOnce.Do(func() {
		src := loadPlayerFrames()
		ghostFrames = make(map[facing4]*ebiten.Image, len(src))

		for dir, f := range src {
			ghostFrames[dir] = whiten(f[0])
		}
	})

	return ghostFrames
}

// whiten copies img with its colours lerped ghostWhiten of the way to white while
// keeping the alpha shape. The white is added through the alpha column of the
// matrix (not a flat translate) so transparent pixels stay transparent -- ebiten
// images are alpha-premultiplied, where a flat add would fringe the edges.
func whiten(img *ebiten.Image) *ebiten.Image {
	b := img.Bounds()
	out := ebiten.NewImage(b.Dx(), b.Dy())

	var m colorm.ColorM

	keep := 1 - ghostWhiten
	m.Scale(keep, keep, keep, 1)
	m.SetElement(0, 3, ghostWhiten) // R += ghostWhiten * alpha
	m.SetElement(1, 3, ghostWhiten)
	m.SetElement(2, 3, ghostWhiten)

	colorm.DrawImage(out, img, m, nil)

	return out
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
	core.Buffs
	core.NetRole
	core.Elevation // ground clearance + body height; see core/elevation.go

	Stats Stats // mutable combat/movement profile (upgrades mutate this)

	username string              // display name (random for now; the wire/chat use it, not the id)
	identity core.PlayerIdentity // the persistent hero this player was spawned from (server-side)
	showName bool                // draw the name above the body (remote teammates only, not you)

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

	corpseDropped bool // a corpse was left for this death (one per death, re-armed on Revive)
	wasAlive      bool // seen genuinely alive at least once -- a mid-run join-ghost never was,
	// so it leaves no corpse (it didn't die here, it just spawned dead)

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
		Stats:  DefaultStats,
		Health: core.NewHealth(DefaultStats.MaxHP),
		// username is a default; AdoptHero clears it for an unnamed new hero.
		username: RandomUsername(),
		facing:   engine.Vector2{Y: 1}, // face down (toward camera) until aimed
		inputFn:  keyboardInput,
	})
	p.SetServer() // authoritative (server / single-player); NewNet flips to remote

	p.sprite = core.AttachSprite(p, func() *ebiten.Image {
		p.frames = loadPlayerFrames()

		return p.frames[faceDown][0]
	})

	// Scale the tall art down, then seat it on the node origin by its pivot.
	// Seated once here, not per frame: the player's Z never changes today. A
	// levitation buff would move it -- call core.SeatSprite from Update at that
	// point.
	if p.sprite != nil {
		p.sprite.Transform().Scale = engine.Vector2{X: spriteScale, Y: spriteScale}
		core.SeatSprite(p.sprite, spriteOrigin(), p.Z)
	}

	// One detect-only hurtbox, routing to the player and dropping out of collision
	// while dead or invulnerable -- that (not a Health check) is how the player's
	// i-frames work: an invulnerable player is simply absent from the collision
	// world, so no hit reaches it (safe because the 1s window outlasts any swing
	// overlapping it).
	//
	// It shares the body's own footprint shape, because in a flat top-down world
	// they ARE the same patch of floor. It exists only to carry a second Layer,
	// not a second geometry.
	invulnGate := func() bool { return !p.IsDead() && !p.Invulnerable() }
	p.AddChild(core.NewHurtbox(p, p.Shape(), core.LayerPlayerHurt, invulnGate))

	// A torch the player always carries: a warm glow that follows them. It only
	// shows where a scene has an engine.LightLayer (the dim forest); in the lit
	// city there is no lightmap, so it costs nothing visible. Parented to the
	// player, it moves for free. Harmless on the headless server (draws nothing).
	torch := engine.NewLight(torchColor, torchRadius)
	torch.Glow = torchGlow // a faint bloom so the flame reads as a light, not just a reveal
	p.AddChild(torch)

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
// too). Lift is the ground clearance, so a levitating player's reflection
// detaches from their feet. No-op on a headless server, which has no sprite.
func (p *Player) EachReflection(emit func(core.Reflection)) {
	if p.sprite == nil {
		return
	}

	emit(core.Reflection{
		Image:     p.sprite.Image,
		Transform: p.sprite.GlobalTransform(),
		Origin:    p.sprite.Origin,
		Alpha:     p.sprite.Alpha,
		Lift:      p.Z,
	})
}

// Center is the player's visual mid-body in world space -- a VIEW-only read (the
// camera frames it so the character sits centred, not their feet). Gameplay never
// calls this: enemies steer at the ground position like the flat top-down world
// they live in, and height is settled by core.Elevation, not by aiming at a
// different point in Y.
func (p *Player) Center() engine.Vector2 {
	return p.Transform().Position.Add(engine.Vector2{Y: -(spriteH/2 + p.Z)})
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
	p.Clear()
	p.kbVel = engine.Vector2{}
	p.corpseDropped = false // re-arm: dying again leaves a fresh corpse
	p.fsm.Start(p, statePlayerAlive)
}

// Kill immediately ends the player's life (HP to 0), bypassing i-frames --
// used by the /kill command. The alive -> ghost transition and corpse drop
// follow on the next Update tick, same as a lethal hit.
func (p *Player) Kill() { p.HP = 0 }

// EnterGhost drops the player straight into the spectator ghost without a real
// death -- used server-side for someone who joins co-op mid-run (the forest), who
// watches until the next city return revives the party.
func (p *Player) EnterGhost() {
	p.HP = 0
	p.fsm.Start(p, statePlayerGhost)
}

// MoveSpeed is the body's current speed: a ghost's GhostSpeed when dead, the
// living Stats.Speed otherwise. The client predictor reads it so a ghost predicts
// at the same speed the server simulates.
func (p *Player) MoveSpeed() float64 {
	if p.IsDead() {
		return GhostSpeed
	}

	return p.Stats.Speed
}

// Identity returns the persistent hero this player maps to (the server links it
// via world.AdoptHero on join). Private -- the auth token, never sent to peers.
func (p *Player) Identity() core.PlayerIdentity { return p.identity }

// SetIdentity binds the player to its persistent hero; server-side only.
func (p *Player) SetIdentity(id core.PlayerIdentity) { p.identity = id }

// Shape is the ground footprint: one square, used as the physics body AND the
// hurtbox. See footprint.
func (p *Player) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: footprint / 2, HalfHeight: footprint / 2}
}

// Shadow sizes the ground shadow from the footprint. It centres on the origin
// for free (the origin IS the ground point), so a levitating player's shadow
// stays on the floor while the sprite rises. A ghost (dead) casts none -- it's a
// spirit.
func (p *Player) Shadow() float64 {
	if p.IsDead() {
		return 0
	}

	return footprint
}

// Layer drops to 0 once dead so the ghost is untargetable -- enemies and shots
// (whose mask includes LayerPlayer/PlayerHurt) pass straight through a spectator.
func (p *Player) Layer() uint32 {
	if p.IsDead() {
		return 0
	}

	return core.LayerPlayer
}

// Mask is LayerWall while alive (stop at walls; doors detect the player via its
// LayerPlayer). A ghost keeps LayerWall and adds LayerDoor so it can take doors
// and follow the living between rooms -- its Layer is 0, so it triggers a door
// only from this side, while enemies and shots still pass through it.
func (p *Player) Mask() uint32 {
	if p.IsDead() {
		return core.LayerWall | core.LayerDoor
	}

	return core.LayerWall
}

// TakeHit satisfies core.Hittable: every hit on the player routes here (through
// its torso hurtbox). A hit from a teammate (co-op) only knocks the player back
// -- no damage, no i-frames -- so you can shove an ally out of danger but never
// hurt them; every other source deals its full damage. Reports whether it landed
// so a projectile can free / a spark can spawn only on a real hit.
func (p *Player) TakeHit(hit core.Hit) bool {
	if hit.Source == p {
		return false // own swing, never self-hits (also guarded at the hitbox)
	}

	if _, teammate := hit.Source.(*Player); teammate {
		p.kbVel = core.Resist(hit.Knockback, p.Stats.Mass) // friendly fire: shove only
		return true
	}

	if p.Hurt(hit.Damage, p.Stats.IFrames) {
		p.kbVel = core.Resist(hit.Knockback, p.Stats.Mass)
		return true
	}

	return false
}

func (p *Player) Update(dt float64) {
	if p.IsServer() {
		p.fsm.Tick(p, dt) // simulate (server / single-player)
	} else {
		// Client render: position is driven externally (prediction/interpolation);
		// here we only reflect synced state -- blink during i-frames. Tick the i-frame
		// timer down locally so the blink phase advances (ApplyNetHealth re-arms it
		// from the server's on/off state).
		p.TickInvuln(dt)
		p.updateBlink()
	}

	// Top-down depth for living and ghost alike (the ghost floats among entities);
	// the corpse it leaves behind sorts itself the same way.
	p.SetZIndex(core.DepthZ(p.Transform().Position.Y))

	p.dropCorpse()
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

	extra := map[string]float64{
		"ack":   float64(p.appliedSeq),
		"hp":    float64(hp),
		"state": st,
		"fx":    p.facing.X,
		"fy":    p.facing.Y,
		"atk":   float64(p.atkSeq),
		"kb":    kb,
	}
	StatsToExtra(extra, p.Stats)

	return engine.Snapshot{
		Kind:    core.KindPlayer,
		Pos:     p.Transform().Position,
		Extra:   extra,
		Strings: map[string]string{"name": p.username},
	}
}

// StatsToExtra writes every Stats field into a wire Extra map (the whole
// profile, not just what's read client-side today -- so a future HUD/tooltip
// can show the rest without wiring up more sync later). Sent every tick like
// the rest of Extra: Stats rarely changes, but the server's existing
// send-on-change filter (Server.snapChanged) already skips a resend of an
// unchanged Msg, so there's no cheaper "on change only" channel here to bother
// building. Exported so the client's reconcileLocal (a different package,
// decoding a raw wire Msg rather than an engine.Snapshot) can decode the same
// shape via StatsFromExtra.
func StatsToExtra(extra map[string]float64, s Stats) {
	extra["maxhp"] = float64(s.MaxHP)
	extra["speed"] = s.Speed
	extra["iframes"] = s.IFrames
	extra["attackdamage"] = float64(s.AttackDamage)
	extra["attackreach"] = s.AttackReach
	extra["attackcd"] = s.AttackCD
	extra["hitknockback"] = s.HitKnockback
	extra["mass"] = s.Mass
}

// StatsFromExtra is StatsToExtra's inverse.
func StatsFromExtra(extra map[string]float64) Stats {
	return Stats{
		MaxHP:        int(extra["maxhp"]),
		Speed:        extra["speed"],
		IFrames:      extra["iframes"],
		AttackDamage: int(extra["attackdamage"]),
		AttackReach:  extra["attackreach"],
		AttackCD:     extra["attackcd"],
		HitKnockback: extra["hitknockback"],
		Mass:         extra["mass"],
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
	p.ApplyNetStats(StatsFromExtra(s.Extra))
}

// ApplyNetHealth syncs HP and the i-frame (blink) state from the server, so the
// HUD and blink read true without simulating combat on the client. Used for the
// local player, whose position comes from prediction, not interpolation.
func (p *Player) ApplyNetHealth(hp int, invuln bool) {
	p.HP = hp

	if hp > 0 {
		p.wasAlive = true // confirmed alive on the client -> a later death leaves a corpse
	}

	if invuln {
		// Rising edge of an i-frame window: arm the countdown. While it's already
		// counting ArmInvuln leaves it alone, so Update can tick it down locally
		// and the blink phase advances (the server only tells us on/off).
		p.ArmInvuln(p.Stats.IFrames)
	} else {
		p.ClearInvuln()
	}
}

// ApplyNetStats syncs the whole Stats profile from the server -- MaxHP mirrors
// into Health.Max (the HUD's heart count) the same way the server's own /stats
// keeps them in sync; Speed feeds local prediction's MoveSpeed. The rest
// (AttackDamage, IFrames, ...) isn't read client-side yet, but arrives too, so
// a future feature (a stats HUD/tooltip) can read it without new sync plumbing.
func (p *Player) ApplyNetStats(s Stats) {
	p.Stats = s
	p.Max = s.MaxHP
}

// ClientControl drives the local player's aim and swing on the client: same rule
// as the server's playerAlive, run locally so your own swing is immediate and
// rides your body (remote -> the spawned hitbox is visual only). Movement itself
// is handled by prediction, not here.
func (p *Player) ClientControl(dir engine.Vector2, attack bool, dt float64) {
	if dir != (engine.Vector2{}) {
		p.facing = dir // aim the sprite (a ghost does only this)
	}

	if p.IsDead() {
		return // a ghost turns to face its heading but never swings
	}

	// Walk animation follows real input, not the predicted position (which a
	// snapshot can rebase after you stop).
	p.inputDriven = true
	p.inputMoving = dir != (engine.Vector2{})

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

	s := core.UIScale(float64(screen.Bounds().Dy()))
	gt := p.GlobalTransform()
	width := engine.TextWidth(p.username)
	// Origin is the feet, so the head is the body height up -- plus the ground
	// clearance, so the name rides a levitating player instead of staying behind.
	topOfBody := gt.Position.Y - (spriteH+p.Z)*gt.Scale.Y

	engine.DrawText(screen, p.username, engine.TextOptions{
		X:     gt.Position.X - width/2,
		Y:     topOfBody - 16*s, // ~one line above the head
		Color: nameColor,
	})
}

// Player states. Singletons; per-player data lives on the Player.
var (
	statePlayerAlive core.State[*Player] = playerAlive{} //nolint:gochecknoglobals
	statePlayerGhost core.State[*Player] = playerGhost{} //nolint:gochecknoglobals
)

// playerAlive runs the normal controller: i-frames, movement, attack.
type playerAlive struct{}

func (playerAlive) Enter(*Player) {}

func (playerAlive) Update(p *Player, dt float64) core.State[*Player] {
	if p.IsDead() {
		return statePlayerGhost
	}

	p.wasAlive = true // genuinely lived (SP/server); a join-ghost never runs this

	p.TickInvuln(dt)
	p.Tick(dt)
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

// playerGhost is the spectator the player becomes on death: it free-roams the
// room at GhostSpeed (its own speed, independent of Stats), takes and deals no
// damage, and collides only with walls. Revive (a city return) sends it back to
// playerAlive.
type playerGhost struct{}

func (playerGhost) Enter(p *Player) {
	p.Velocity = engine.Vector2{}
	p.kbVel = engine.Vector2{}
	p.ClearInvuln() // a ghost isn't invulnerable -- otherwise i-frames stick on
	// forever (this state ticks them down only via the alive path) and the synced
	// "invuln" flag keeps the client blinking.
	p.Clear() // a dead player can't be burning/slowed/etc as a ghost
}

func (playerGhost) Update(p *Player, dt float64) core.State[*Player] {
	if !p.IsDead() { // revived (Revive forces alive too; this keeps the state honest)
		return statePlayerAlive
	}

	if p.doorCD > 0 {
		p.doorCD -= dt
	}

	dir, _, seq := p.inputFn() // movement only -- a ghost can't attack
	p.appliedSeq = seq

	if dir != (engine.Vector2{}) {
		p.facing = dir
	}

	p.Velocity = dir.Scale(GhostSpeed)

	return statePlayerGhost
}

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

	// Server swing resolves hits; a client swing is visual only (Server=false).
	// It hits enemy hurtboxes (damage) and other players' hurtboxes (shove, no
	// damage -- the co-op rule, decided in the receiver's TakeHit).
	hb := core.NewHitbox(core.HitboxParams{
		Hit: core.Hit{
			Damage:    p.Stats.AttackDamage,
			Knockback: aim.Scale(p.Stats.HitKnockback),
			Source:    p,
		},
		Shape:  engine.RectShape{HalfWidth: swingW / 2, HalfHeight: swingH / 2},
		Layer:  core.LayerPlayerHit,
		Mask:   core.LayerEnemyHurt | core.LayerPlayerHurt,
		Life:   swingLife,
		Tint:   swingTint,
		Server: p.IsServer(),

		// Draw the swing at mid-body, riding the player's own elevation so a
		// levitating player's swing rises with them. View-only (see swingZ).
		Z: p.Z + swingZ,
	})

	// Reach out along the facing FROM THE GROUND ORIGIN -- a flat, top-down offset,
	// no chest fudge in Y. (hb is a child of the player, so it rides them.)
	hb.Transform().Position = aim.Scale(p.Stats.AttackReach)

	p.QueueAddChild(hb)
}

// dropCorpse leaves a body at the death spot on the frame the player dies; the
// player then floats on as a ghost. Visual only -- skipped on the headless server
// (no sprite), where a corpse is neither needed nor networked, so each client and
// single-player drops its own.
func (p *Player) dropCorpse() {
	if !p.IsDead() || !p.wasAlive || p.corpseDropped || p.sprite == nil {
		return
	}

	p.corpseDropped = true

	if par := p.Parent(); par != nil {
		par.QueueAddChild(newCorpse(p.Transform().Position))
	}
}

// animate drives the walk/idle sprite from facing and whether the body actually
// moved this frame (on-screen position delta, so it reads the same for the
// server sim, the predicted local player, and an interpolated teammate). No-op
// on the headless server, which builds no sprite.
func (p *Player) animate(dt float64) {
	if p.sprite == nil {
		return
	}

	if p.IsDead() { // ghost: one pale idle pose per direction, no walk cycle
		p.sprite.Image = loadGhostFrames()[facingToDir(p.facing)]
		p.sprite.Alpha = ghostAlpha

		return
	}

	set := p.frames[facingToDir(p.facing)]

	if !p.movingForAnim(dt) {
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

// The player's hurtbox is a core.Hurtbox attached in New (see there): a
// detect-only region sharing the body's own ground footprint, which routes hits
// to the player. It exists only because a Collidable has ONE Layer, and the body
// needs LayerPlayer (walls, doors, enemy push-out) while attacks look for
// LayerPlayerHurt -- not because the two occupy different space. They don't:
// height, not geometry, is what decides whether an attack connects.
