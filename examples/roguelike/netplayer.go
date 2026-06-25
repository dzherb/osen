package main

import (
	"image/color"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/game"
)

const playerHalf = 12 // player is 24x24, like single-player

// stepPlayer integrates one command into a position -- the shared movement rule.
// The client predictor and the server both use it (the server via velocity +
// physics, which adds wall resolution on top), so prediction matches the server
// except right at a wall.
func stepPlayer(pos engine.Vector2, c command) engine.Vector2 {
	return pos.Add(normalize(engine.Vector2{X: c.dx, Y: c.dy}).Scale(coopSpeed * c.dt))
}

func normalize(v engine.Vector2) engine.Vector2 {
	l := v.Length()
	if l == 0 {
		return engine.Vector2{}
	}

	return v.Scale(1 / l)
}

// --- ServerPlayer (authoritative) ------------------------------------------

// ServerPlayer is the authoritative node for a connected client. It is a
// kinematic body (so PhysicsWorld stops it at the room walls) driven by the
// latest input the network goroutine wrote under mu.
type ServerPlayer struct {
	engine.BaseNode
	engine.RigidBody
	engine.CollisionState

	mu     sync.Mutex
	dx, dy float64
	seq    uint64

	applied uint64 // last applied seq; sim goroutine only, echoed as the ack
}

func newServerPlayer(pos engine.Vector2) *ServerPlayer {
	p := engine.InitNode(&ServerPlayer{})
	p.SetName("Player")
	p.Transform().Position = pos

	return p
}

func (p *ServerPlayer) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: playerHalf, HalfHeight: playerHalf}
}
func (p *ServerPlayer) Layer() uint32 { return game.LayerPlayer }
func (p *ServerPlayer) Mask() uint32  { return game.LayerWall } // stop at walls

func (p *ServerPlayer) Update(_ float64) {
	p.mu.Lock()
	dx, dy, seq := p.dx, p.dy, p.seq
	p.mu.Unlock()

	p.applied = seq
	p.Velocity = normalize(
		engine.Vector2{X: dx, Y: dy},
	).Scale(coopSpeed)
	// physics integrates+resolves
}

func (p *ServerPlayer) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{
		Kind:  kindPlayer,
		Pos:   p.Transform().Position,
		Extra: map[string]float64{"ack": float64(p.applied)},
	}
}

func (p *ServerPlayer) ApplyNetworkSnapshot(engine.Snapshot) {} // authoritative
func (p *ServerPlayer) Authority() engine.Authority          { return engine.AuthorityServer }

func (p *ServerPlayer) setInput(m Msg) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.dx, p.dy = m.DX, m.DY
	p.seq = m.Seq
}

// --- LocalPlayer (client: the one you control) -----------------------------

// LocalPlayer reads input, predicts immediately (zero latency), and reconciles
// against server snapshots. Its transform follows the prediction.
type LocalPlayer struct {
	engine.BaseNode

	out     chan<- Msg
	predict inputPredictor
	img     *ebiten.Image
}

func newLocalPlayer(out chan<- Msg) *LocalPlayer {
	p := engine.InitNode(&LocalPlayer{out: out, predict: newInputPredictor(stepPlayer)})
	p.SetName("You")

	return p
}

func (p *LocalPlayer) Update(dt float64) {
	cmd := p.predict.Push(p.readInput(dt))
	p.Transform().Position = p.predict.Position()

	select {
	case p.out <- Msg{T: msgInput, Seq: cmd.seq, DX: cmd.dx, DY: cmd.dy}:
	default: // write goroutine busy; drop this frame's input rather than stall
	}
}

func (p *LocalPlayer) ApplyNetworkSnapshot(engine.Snapshot) {} // driven by prediction, not interp
func (p *LocalPlayer) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: kindPlayer, Pos: p.Transform().Position}
}
func (p *LocalPlayer) Authority() engine.Authority { return engine.AuthorityRemote }

func (p *LocalPlayer) Draw(screen *ebiten.Image) {
	if p.img == nil {
		p.img = filled(2*playerHalf, color.RGBA{R: 80, G: 180, B: 255, A: 255})
	}

	drawAt(screen, p.img, p.GlobalTransform().Position)
}

func (p *LocalPlayer) readInput(dt float64) command {
	var dx, dy float64

	if engine.IsActionPressed("move_left") {
		dx--
	}

	if engine.IsActionPressed("move_right") {
		dx++
	}

	if engine.IsActionPressed("move_up") {
		dy--
	}

	if engine.IsActionPressed("move_down") {
		dy++
	}

	return command{dx: dx, dy: dy, dt: dt}
}

// reconcile forwards an authoritative snapshot to the predictor and keeps the
// transform on the corrected position (called from the client message pump).
func (p *LocalPlayer) reconcile(serverPos engine.Vector2, ack uint64) {
	p.predict.Reconcile(serverPos, ack)
	p.Transform().Position = p.predict.Position()
}

// --- RemotePlayer (client: another player) ---------------------------------

// RemotePlayer is passive: position comes from NetworkInterpolator. Built by the
// SpawnRegistry, hence the Synchronizable return.
type RemotePlayer struct {
	engine.BaseNode

	img *ebiten.Image
}

func newRemotePlayer() engine.Synchronizable {
	p := engine.InitNode(&RemotePlayer{})
	p.SetName("Peer")

	return p
}

func (p *RemotePlayer) ApplyNetworkSnapshot(s engine.Snapshot) { p.Transform().Position = s.Pos }
func (p *RemotePlayer) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: kindPlayer, Pos: p.Transform().Position}
}
func (p *RemotePlayer) Authority() engine.Authority { return engine.AuthorityRemote }

func (p *RemotePlayer) Draw(screen *ebiten.Image) {
	if p.img == nil {
		p.img = filled(2*playerHalf, color.RGBA{R: 120, G: 230, B: 140, A: 255})
	}

	drawAt(screen, p.img, p.GlobalTransform().Position)
}

// --- drawing helpers -------------------------------------------------------

func filled(size int, c color.Color) *ebiten.Image {
	img := ebiten.NewImage(size, size)
	img.Fill(c)

	return img
}

func drawAt(screen, img *ebiten.Image, pos engine.Vector2) {
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(pos.X-playerHalf, pos.Y-playerHalf)
	screen.DrawImage(img, op)
}
