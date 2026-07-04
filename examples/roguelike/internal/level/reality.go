package level

import (
	"hash/fnv"
	"image/color"
	"math/rand"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/pickup"
	"osen/examples/roguelike/internal/player"
)

// seedAlphabet skips visually confusable characters (0/O, 1/I) so a seed can
// be read aloud or typed back in, Isaac-style.
const seedAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// hashSeed derives the int64 the RNG needs from the 8-character seed string.
func hashSeed(b []byte) int64 {
	h := fnv.New64a()
	h.Write(b)

	return int64(h.Sum64())
}

// newSeed mints a fresh run seed as an 8-character string (the form shown to
// the player) and hashes it into the int64 the RNG actually needs.
func newSeed() (str string, n int64) {
	b := make([]byte, 8)
	for i := range b {
		b[i] = seedAlphabet[rand.Intn(len(seedAlphabet))]
	}

	return string(b[:4]) + " " + string(b[4:]), hashSeed(b)
}

// parseSeed validates a player-typed seed (spaces and case ignored) and
// returns it in canonical display form plus its hashed RNG value. ok is
// false when s isn't 8 characters from seedAlphabet.
func parseSeed(s string) (str string, n int64, ok bool) {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	if len(s) != 8 {
		return "", 0, false
	}

	for _, c := range s {
		if !strings.ContainsRune(seedAlphabet, c) {
			return "", 0, false
		}
	}

	return s[:4] + " " + s[4:], hashSeed([]byte(s)), true
}

const gateSize = 110 * core.Scale // bigger than a room door: everyone has to stand on it together

var gateColor = color.RGBA{R: 90, G: 200, B: 120, A: 255} //nolint:gochecknoglobals

// ForestGate is the city's exit to a forest run. Like a Door it's a player-only
// trigger that never pushes, but instead of moving one player it watches for
// EVERY alive player standing on it at once, then reports AllPresent. The
// RealityDirector polls that flag and performs the scene switch, so the Goto
// happens from outside this scene's own update traversal. Inert on a client
// (active off), where the server drives transitions.
type ForestGate struct {
	engine.BaseNode
	engine.CollisionState

	active     bool
	allPresent bool
}

func newForestGate(localPos engine.Vector2, active bool) *ForestGate {
	g := engine.InitNode(&ForestGate{active: active})
	g.Transform().Position = localPos
	g.SetName("ForestGate")

	core.AttachSprite(g, gateImage)

	return g
}

func (g *ForestGate) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: gateSize / 2, HalfHeight: gateSize / 2}
}
func (g *ForestGate) Layer() uint32 { return core.LayerDoor }
func (g *ForestGate) Mask() uint32  { return core.LayerPlayer }

func (g *ForestGate) Update(float64) {
	if g.active {
		g.allPresent = g.everyoneOn()
	}
}

// AllPresent reports whether every alive player is currently standing on the gate
// (computed each tick while active).
func (g *ForestGate) AllPresent() bool { return g.allPresent }

// everyoneOn is true when there is at least one alive player and all of them are
// currently overlapping the gate -- the "gather at the exit together" rule.
func (g *ForestGate) everyoneOn() bool {
	alive := core.Collect(core.Root(g), func(p *player.Player) bool { return !p.IsDead() })
	if len(alive) == 0 {
		return false
	}

	on := map[engine.NodeID]bool{}

	for _, c := range g.CollidingWith() {
		if p, ok := c.(*player.Player); ok {
			on[p.ID()] = true
		}
	}

	for _, p := range alive {
		if !on[p.ID()] {
			return false
		}
	}

	return true
}

var gateImg *ebiten.Image //nolint:gochecknoglobals

func gateImage() *ebiten.Image {
	if gateImg == nil {
		gateImg = core.SolidImage(gateSize, gateColor)
	}

	return gateImg
}

// SpawnPos is the world point a player appears at in either reality: both the
// city and a forest's start room sit at the grid origin, centered here.
func SpawnPos() engine.Vector2 {
	return engine.Vector2{X: RoomW / 2, Y: RoomH / 2}
}

// --- Shared scene building --------------------------------------------------
//
// buildReality, placePlayer, and attachView are the primitives every mode shares
// so single-player, the co-op server, and the co-op client lay a reality out the
// same way. authoritative gates the parts a client receives over the network
// instead of building locally: enemies, working doors, and a live forest gate.

func buildReality(r core.Reality, seed int64, authoritative bool) (
	scene *engine.Scene,
	start *Room,
	gate *ForestGate,
	cells map[cell]bool,
	rooms map[cell]*Room,
) {
	if r == core.City {
		scene, start, gate = cityEnv(authoritative)
		if authoritative {
			scene.AddChild(pickup.NewCapper(pickup.MaxLive)) // debug spawns can pile up here too
		}

		return scene, start, gate, nil, nil
	}

	var rng *rand.Rand

	scene, rooms, cells, rng = buildRoomScene(seed, authoritative)
	if authoritative {
		spawnEnemies(scene, rooms, rng)
		scene.AddChild(pickup.NewCapper(pickup.MaxLive))
	}

	return scene, rooms[cell{}], nil, cells, rooms
}

// cityEnv builds the city environment: the room plus the forest gate (active on
// the authority, inert on a client).
func cityEnv(gateActive bool) (*engine.Scene, *Room, *ForestGate) {
	scene := engine.NewScene()
	room := newCityRoom()
	scene.AddChild(room)
	addBorderWalls(scene, room) // walls at scene level (ZWall) so shadows pass under them

	gate := newForestGate(engine.Vector2{X: RoomW / 2, Y: RoomH/2 - 220*core.Scale}, gateActive)
	room.AddChild(gate)

	return scene, room, gate
}

// placePlayer drops p into scene at the start room's spawn (and tags that room
// for the camera clamp). View nodes are wired separately.
func placePlayer(scene *engine.Scene, start *Room, p *player.Player) {
	p.SetRoom(start)
	p.Transform().Position = start.Transform().Position.Add(SpawnPos())
	scene.AddChild(p)
}

// attachView wires a local player's camera rig, HUD, and (in the forest) the
// minimap. Single-player and the client use it; the headless server does not.
func attachView(
	scene *engine.Scene,
	cam *engine.Camera,
	p *player.Player,
	r core.Reality,
	cells map[cell]bool,
) {
	userZoom = 1 // reset the player's zoom preference on a fresh session/scene

	// Ground shadows under every entity, one flat layer below them (cosmetic, so
	// view-only -- the headless server never builds one).
	scene.AddChild(core.NewShadowLayer())

	scene.AddChild(NewCameraRig(cam, p))
	scene.AddChild(player.NewHUD(p))

	if r == core.Forest {
		scene.AddChild(NewMinimap(cells, p))
		// The forest is dim: composite a lightmap over it (the player carries a
		// torch; a campfire near the start room shows two glows reinforcing).
		scene.AddChild(newForestLighting())
		scene.AddChild(
			NewCampfire(SpawnPos().Add(engine.Vector2{X: 150 * core.Scale, Y: -40 * core.Scale})),
		)
	}
}

// BuildAuthoritativeReality builds the headless server scene for reality r and
// drops the given players in at the spawn. No view (the server draws nothing).
func BuildAuthoritativeReality(
	r core.Reality, seed int64, players []*player.Player,
) (*engine.Scene, *ForestGate) {
	scene, start, gate, _, _ := buildReality(r, seed, true)
	for _, p := range players {
		placePlayer(scene, start, p)
	}

	return scene, gate
}

// BuildClientReality builds the client's view of reality r from the server's
// seed: inert environment (the server owns enemies/doors/gate) plus the local
// player with its camera/HUD, and -- in the forest -- the minimap and a room
// tracker (the client derives its room geometrically since its doors are inert).
func BuildClientReality(
	r core.Reality,
	seed int64,
	cam *engine.Camera,
	local *player.Player,
) *engine.Scene {
	scene, start, _, cells, rooms := buildReality(r, seed, false)
	placePlayer(scene, start, local)
	attachView(scene, cam, local, r, cells)

	if r == core.Forest {
		scene.AddChild(newRoomTracker(rooms, local))
	}

	return scene
}

// --- Director ---------------------------------------------------------------

// Log routes game-log lines for whichever mode is running: single-player pushes
// to the on-screen log, the co-op server sends over the wire. Broadcast reaches
// everyone; To addresses one player personally; ToOthers everyone but that
// player (a no-op in single-player, where there is no one else). One interface
// so cross-mode callers -- the director, a DeathWatcher -- never branch on mode;
// the right implementation (SinglePlayerHost / serverHost) is substituted.
type Log interface {
	Broadcast(text string, kind core.LogKind)
	To(p *player.Player, text string, kind core.LogKind)
	ToOthers(p *player.Player, text string, kind core.LogKind)
}

// RealityHost abstracts what a RealityDirector needs that differs between
// single-player and the co-op server: who travels between realities, how a
// reality's scene is built (with a local view in single-player, headless on the
// server), and what to do after a switch (the server broadcasts it). The
// director owns the rules, so SP and co-op match. Where game-log lines go is a
// separate concern -- see Log, which the director also holds.
type RealityHost interface {
	Players() []*player.Player
	BuildScene(r core.Reality, seed int64, players []*player.Player) (*engine.Scene, *ForestGate)
	OnSwitch(r core.Reality, seed int64)
}

// RealityDirector owns the city<->forest cycle for any authority (single-player
// or the co-op server). It lives in the Persistent bucket so it survives scene
// swaps and updates after the current scene (Persistent sits at a higher z),
// letting it reparent players and Goto from outside the scene's own traversal.
type RealityDirector struct {
	engine.BaseNode

	eng  *engine.Engine
	host RealityHost
	log  Log // where transition/rerun lines go; orthogonal to host

	started bool
	reality core.Reality
	gate    *ForestGate
	seed    int64
	seedStr string
}

func NewRealityDirector(eng *engine.Engine, host RealityHost, log Log) *RealityDirector {
	d := engine.InitNode(&RealityDirector{eng: eng, host: host, log: log})
	d.SetName("RealityDirector")

	return d
}

// Reality and Seed expose the active place (the co-op server reads them for the
// welcome and the reality re-broadcast).
func (d *RealityDirector) Reality() core.Reality { return d.reality }
func (d *RealityDirector) Seed() int64           { return d.seed }

// SeedString is the player-facing form of Seed (an Isaac-style short code),
// shown by /seed.
func (d *RealityDirector) SeedString() string { return d.seedStr }

// Players and Scene expose who's in the run and the live world root, for
// debug/admin commands that need to find a player or spawn something into the
// current scene (e.g. /rocks).
func (d *RealityDirector) Players() []*player.Player { return d.host.Players() }
func (d *RealityDirector) Scene() engine.Node        { return d.eng.Scenes.Current() }

// EnterCity starts (or restarts) the cycle in the city hub. Call once after
// character creation; a forest wipe also lands here.
func (d *RealityDirector) EnterCity() { d.switchTo(core.City) }

func (d *RealityDirector) Update(float64) {
	switch d.reality {
	case core.City:
		if d.gate != nil && d.gate.AllPresent() {
			d.switchTo(core.Forest)
		}
	case core.Forest:
		if d.allDead() {
			d.switchTo(core.City)
		}
	}
}

// Rerun restarts the current forest run from the start, reviving the whole
// party. With no seed override it keeps the same seed (same layout); passing
// seedStr/seed (from parseSeed) switches to that seed instead, for a
// specific layout on request. It reports whether it ran -- false outside the
// forest, so a caller can tell the player it only works there. In co-op the
// server rebuilds its authoritative scene and the normal snapshot/despawn flow
// carries the reset to clients (same seed => identical geometry, so no reality
// switch is broadcast).
func (d *RealityDirector) Rerun(seedStr string, seed int64) bool {
	if d.reality != core.Forest {
		return false
	}

	if seedStr != "" {
		d.seedStr, d.seed = seedStr, seed
	}

	players := d.host.Players()
	for _, p := range players {
		if par := p.Parent(); par != nil {
			par.RemoveChild(p)
		}

		p.Revive() // a fresh run: everyone back to full health at the start
	}

	scene, gate := d.host.BuildScene(core.Forest, d.seed, players)
	d.gate = gate

	d.log.Broadcast(i18n.T("reality.rerun"), core.LogGlobal)
	d.eng.Scenes.Goto(scene)

	return true
}

// switchTo carries the party into reality r: detach players from the old scene,
// revive them when arriving in the city, build the new scene with them in it,
// announce the change, and install it. The same path runs for single-player and
// the server -- only the host differs.
func (d *RealityDirector) switchTo(r core.Reality) {
	players := d.host.Players()
	for _, p := range players {
		if par := p.Parent(); par != nil {
			par.RemoveChild(p)
		}

		if r == core.City {
			p.Revive()
		}
	}

	if r == core.Forest {
		d.seedStr, d.seed = newSeed()
	}

	scene, gate := d.host.BuildScene(r, d.seed, players)
	d.gate, d.reality = gate, r

	if d.started { // no line for the very first city entry (start / after creation)
		d.log.Broadcast(transitionLine(r), core.LogGlobal)
	}

	d.started = true

	d.eng.Scenes.Goto(scene)
	d.host.OnSwitch(r, d.seed)
}

// transitionLine is the game-log line for arriving in r, shared by SP and co-op.
// Only city<->forest exist, so the destination names it.
//
// ponytail: in co-op the host generates this text and broadcasts it, so all
// clients read it in the host's language. Per-client translation would mean
// sending a key over the wire and translating on receipt -- not worth it for a
// log line; revisit if chat/log localization per client ever matters.
func transitionLine(r core.Reality) string {
	if r == core.City {
		return i18n.T("reality.party_fallen")
	}

	return i18n.T("reality.into_forest")
}

// allDead reports whether every player in the current scene is dead (and there is
// at least one) -- the forest wipe that sends the party back to the city.
func (d *RealityDirector) allDead() bool {
	players := core.Collect(d.eng.Scenes.Current(), func(*player.Player) bool { return true })
	if len(players) == 0 {
		return false
	}

	for _, p := range players {
		if !p.IsDead() {
			return false
		}
	}

	return true
}

// SinglePlayerHost drives a RealityDirector for single-player: one local player,
// scenes built with the camera/HUD/minimap, and no post-switch broadcast. Log
// lines are a separate concern -- see NewLocalLog.
type SinglePlayerHost struct {
	cam     *engine.Camera
	gameLog *GameLog
	player  *player.Player
}

func NewSinglePlayerHost(cam *engine.Camera, gameLog *GameLog, p *player.Player) *SinglePlayerHost {
	return &SinglePlayerHost{cam: cam, gameLog: gameLog, player: p}
}

func (h *SinglePlayerHost) Players() []*player.Player { return []*player.Player{h.player} }

func (h *SinglePlayerHost) BuildScene(
	r core.Reality, seed int64, players []*player.Player,
) (*engine.Scene, *ForestGate) {
	scene, start, gate, cells, _ := buildReality(r, seed, true)
	for _, p := range players {
		placePlayer(scene, start, p)
	}

	attachView(scene, h.cam, h.player, r, cells)

	if r == core.Forest { // no combat (so no death) in the safe city hub
		scene.AddChild(NewDeathWatcher(h.player, NewLocalLog(h.gameLog)))
	}

	return scene, gate
}

func (h *SinglePlayerHost) OnSwitch(core.Reality, int64) {}
