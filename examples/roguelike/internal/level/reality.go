package level

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

const gateSize = 110 // bigger than a room door: everyone has to stand on it together

var gateColor = color.RGBA{R: 90, G: 200, B: 120, A: 255} //nolint:gochecknoglobals

// forestGate is the city's exit to a forest run. Like a Door it's a player-only
// trigger that never pushes, but instead of moving one player it watches for
// EVERY alive player standing on it at once, then reports allPresent. The
// RealityDirector reads that flag and performs the scene switch, so the Goto
// happens from outside this scene's own update traversal. Inert on a client
// (active off), where the server drives transitions.
type forestGate struct {
	engine.BaseNode
	engine.CollisionState

	active     bool
	allPresent bool
}

func newForestGate(localPos engine.Vector2, active bool) *forestGate {
	g := engine.InitNode(&forestGate{active: active})
	g.Transform().Position = localPos
	g.SetName("ForestGate")

	core.AttachSprite(g, gateImage)

	return g
}

func (g *forestGate) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: gateSize / 2, HalfHeight: gateSize / 2}
}
func (g *forestGate) Layer() uint32 { return core.LayerDoor }
func (g *forestGate) Mask() uint32  { return core.LayerPlayer }

func (g *forestGate) Update(float64) {
	if g.active {
		g.allPresent = g.everyoneOn()
	}
}

// everyoneOn is true when there is at least one alive player and all of them are
// currently overlapping the gate -- the "gather at the exit together" rule.
func (g *forestGate) everyoneOn() bool {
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

// cityScene builds the single-player city hub: one room, the forest gate, the
// player at the spawn, and the camera + HUD. No minimap -- that's a forest-only
// readout. Returns the gate so the director can poll it.
func cityScene(cam *engine.Camera, p *player.Player) (*engine.Scene, *forestGate) {
	cam.Zoom = 1

	scene := engine.NewScene()
	room := newCityRoom()
	scene.AddChild(room)

	gate := newForestGate(engine.Vector2{X: RoomW / 2, Y: RoomH/2 - 220}, true)
	room.AddChild(gate)

	p.SetRoom(room)
	p.Transform().Position = citySpawn(room)
	scene.AddChild(p)

	scene.AddChild(NewCameraRig(cam, p))
	scene.AddChild(player.NewHUD(p))

	return scene, gate
}

// citySpawn is the world-space point every player appears at in the city (its
// center) -- the landing spot after a forest wipe.
func citySpawn(room *Room) engine.Vector2 {
	return room.Transform().Position.Add(engine.Vector2{X: RoomW / 2, Y: RoomH / 2})
}

// RealityDirector owns the city<->forest transitions for single-player. It lives
// in the Persistent bucket so it survives scene swaps and so its Update runs
// after the current scene's (Persistent sits at a higher z), letting it reparent
// the player and Goto a new scene safely from outside the scene's own traversal.
// The transitions are written as authoritative rules (collect players, check a
// condition, switch) so the co-op server can reuse the same logic.
type RealityDirector struct {
	engine.BaseNode

	eng     *engine.Engine
	gameLog *GameLog
	player  *player.Player

	reality core.Reality
	gate    *forestGate
}

func NewRealityDirector(eng *engine.Engine, gameLog *GameLog, p *player.Player) *RealityDirector {
	d := engine.InitNode(&RealityDirector{eng: eng, gameLog: gameLog, player: p})
	d.SetName("RealityDirector")

	return d
}

// EnterCity drops the player into the city hub, reviving them first (this is also
// where a forest wipe lands). Call once after character creation to start there.
func (d *RealityDirector) EnterCity() {
	d.detachPlayer()
	d.player.Revive()

	scene, gate := cityScene(d.eng.Camera, d.player)
	d.gate = gate
	d.reality = core.City
	d.eng.Scenes.Goto(scene)
}

func (d *RealityDirector) Update(float64) {
	switch d.reality {
	case core.City:
		if d.gate != nil && d.gate.allPresent {
			d.enterForest()
		}
	case core.Forest:
		if d.allDead() {
			d.gameLog.Push("The party has fallen. Back to the city.", core.LogGlobal)
			d.EnterCity()
		}
	}
}

// enterForest generates a fresh forest run and drops the player at its start.
func (d *RealityDirector) enterForest() {
	d.detachPlayer()

	d.gate = nil
	d.reality = core.Forest
	d.eng.Scenes.Goto(NewFloor(d.eng.Camera, d.gameLog, d.player))
}

// detachPlayer unhooks the player from its current scene so a Goto (which frees
// that scene) doesn't take the player with it -- the next builder re-adds it.
func (d *RealityDirector) detachPlayer() {
	if par := d.player.Parent(); par != nil {
		par.RemoveChild(d.player)
	}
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
