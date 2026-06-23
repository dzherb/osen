package main

import (
	"image/color"
	"math"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// reconcileRate is how fast the idle prediction eases back onto the server
// position, per second; ~15 closes the gap within a few frames.
const reconcileRate = 15.0

// --- LocalPlayer (client: the player you control) --------------------------

// LocalPlayer reads input in its own Update and sends it to the server. Its
// rendered (solid) position is server-authoritative via NetworkInterpolator,
// while `predicted` is integrated locally from the same input the server will
// apply. The ghost is drawn at the predicted position, so the gap between
// solid and ghost is exactly the input→ack latency — visible whether you move
// with the keyboard or drag with the mouse.
type LocalPlayer struct {
	engine.BaseNode
	img, hover, ghost *ebiten.Image // created lazily on first Draw (client only)
	hitbox            *engine.CollisionShape
	out               chan<- Msg
	dragging          bool
	cursor            engine.Vector2
	predicted         engine.Vector2
}

func newLocalPlayer(out chan<- Msg) *LocalPlayer {
	p := engine.InitNode(&LocalPlayer{out: out})

	p.hitbox = engine.NewCollisionShape(engine.RectShape{HalfWidth: 12, HalfHeight: 12})
	p.AddChild(p.hitbox)
	p.AddChild(newOrbiter(color.RGBA{R: 255, G: 255, B: 255, A: 255}, 22, 3.0, 5))

	return p
}

func (p *LocalPlayer) Update(dt float64) {
	cx, cy := ebiten.CursorPosition()
	p.cursor = engine.Vector2{X: float64(cx), Y: float64(cy)}

	// Drag starts only when you press on the player's own hitbox (the topmost
	// pick) and holds until release — the same poll-style API the showcase example
	// uses for hover/press.
	if p.hitbox.JustPressed() {
		p.dragging = true
	}

	if p.dragging && !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		p.dragging = false
	}

	msg := p.buildInput()
	p.reconcile(msg, dt)
	p.send(msg)
}

func (p *LocalPlayer) ApplyNetworkSnapshot(s engine.Snapshot) {
	p.Transform().Position = s.Pos
}

func (p *LocalPlayer) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: kindPlayer, Pos: p.Transform().Position}
}

func (p *LocalPlayer) Authority() engine.Authority { return engine.AuthorityRemote }

func (p *LocalPlayer) Draw(screen *ebiten.Image) {
	if p.img == nil {
		p.img = filled(24, color.RGBA{R: 255, G: 220, B: 60, A: 255})
		p.hover = filled(24, color.RGBA{R: 255, G: 255, B: 180, A: 255})
		p.ghost = filled(24, color.RGBA{R: 155, G: 120, B: 30, A: 70})
	}

	body := p.img
	if p.hitbox.IsHovered() || p.dragging {
		body = p.hover
	}

	gt := p.GlobalTransform()
	drawAt(screen, body, gt.Position, 12)

	// Ghost = locally predicted position; solid = server-confirmed. They sit
	// on top of each other on a perfect link and pull apart as you crank the
	// network-sim presets (keys 1-5).
	if p.predicted.Sub(gt.Position).Length() > 2 {
		drawAt(screen, p.ghost, p.predicted, 12)
	}
}

// reconcile drives the local prediction. While there is input it integrates
// the same way ServerPlayer.Update does, so the ghost leads the confirmed
// square by roughly the round-trip lag. With no input it eases the prediction
// back onto the server position: client integrates at frame rate and the
// server at tick rate, with partial steps at the start/stop edges, so the two
// accumulate a small offset — without this pull the ghost would sit a few
// pixels off until you moved again.
//
// ponytail: cosmetic convergence, not true reconciliation. The principled fix
// is input replay — tag inputs with a seq, have the server ack the last one it
// applied, rebase the prediction on that acked snapshot and replay the unacked
// inputs. Add it if the demo ever needs frame-exact prediction.
func (p *LocalPlayer) reconcile(msg Msg, dt float64) {
	if msg.Drag {
		p.predicted = engine.Vector2{X: msg.TX, Y: msg.TY}

		return
	}

	if msg.DX != 0 || msg.DY != 0 {
		p.predicted.X += msg.DX * playerSpeed * dt
		p.predicted.Y += msg.DY * playerSpeed * dt

		return
	}

	server := p.GlobalTransform().Position
	p.predicted = p.predicted.Lerp(server, math.Min(1, dt*reconcileRate))
}

func (p *LocalPlayer) buildInput() Msg {
	if p.dragging {
		return Msg{T: msgTypeInput, Drag: true, TX: p.cursor.X, TY: p.cursor.Y}
	}

	var dx, dy float64

	if ebiten.IsKeyPressed(ebiten.KeyArrowLeft) || ebiten.IsKeyPressed(ebiten.KeyA) {
		dx--
	}

	if ebiten.IsKeyPressed(ebiten.KeyArrowRight) || ebiten.IsKeyPressed(ebiten.KeyD) {
		dx++
	}

	if ebiten.IsKeyPressed(ebiten.KeyArrowUp) || ebiten.IsKeyPressed(ebiten.KeyW) {
		dy--
	}

	if ebiten.IsKeyPressed(ebiten.KeyArrowDown) || ebiten.IsKeyPressed(ebiten.KeyS) {
		dy++
	}

	return Msg{T: msgTypeInput, DX: dx, DY: dy}
}

func (p *LocalPlayer) send(msg Msg) {
	select {
	case p.out <- msg:
	default: // write goroutine busy; drop this frame's input rather than stall Update
	}
}

// --- RemotePlayer (client: someone else) -----------------------------------

// RemotePlayer is passive: position comes entirely from NetworkInterpolator.
// It is built by the SpawnRegistry, never directly, hence the Synchronizable
// return type.
type RemotePlayer struct {
	engine.BaseNode
	img *ebiten.Image
}

func newRemotePlayer() engine.Synchronizable {
	p := engine.InitNode(&RemotePlayer{})
	p.AddChild(newOrbiter(color.RGBA{R: 200, G: 220, B: 255, A: 255}, 22, 3.0, 5))

	return p
}

func (p *RemotePlayer) ApplyNetworkSnapshot(s engine.Snapshot) {
	p.Transform().Position = s.Pos
}

func (p *RemotePlayer) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: kindPlayer, Pos: p.Transform().Position}
}

func (p *RemotePlayer) Authority() engine.Authority { return engine.AuthorityRemote }

func (p *RemotePlayer) Draw(screen *ebiten.Image) {
	if p.img == nil {
		p.img = filled(24, color.RGBA{R: 80, G: 160, B: 255, A: 255})
	}

	drawAt(screen, p.img, p.GlobalTransform().Position, 12)
}

// --- ServerPlayer (server: authoritative simulation) -----------------------

// ServerPlayer is the authoritative node for a connected client. Its Update
// runs in the server's headless engine and applies the latest input the
// network goroutine wrote (under mu). It carries a hitbox so crates can detect
// and be shoved by it.
type ServerPlayer struct {
	engine.BaseNode

	mu     sync.Mutex // input is written by the conn goroutine, read by the sim
	dx, dy float64
	drag   bool
	tx, ty float64
}

func newServerPlayer(pos engine.Vector2) *ServerPlayer {
	p := engine.InitNode(&ServerPlayer{})
	p.Transform().Position = pos

	hitbox := engine.NewCollisionShape(engine.RectShape{HalfWidth: 12, HalfHeight: 12})
	hitbox.SetLayer(layerPlayer)
	hitbox.SetMask(0) // players don't react to anything; crates read the overlap
	p.AddChild(hitbox)

	return p
}

func (p *ServerPlayer) Update(dt float64) {
	p.mu.Lock()
	dx, dy, drag, tx, ty := p.dx, p.dy, p.drag, p.tx, p.ty
	p.mu.Unlock()

	t := p.Transform()
	if drag {
		t.Position = engine.Vector2{X: tx, Y: ty}

		return
	}

	t.Position.X += dx * playerSpeed * dt
	t.Position.Y += dy * playerSpeed * dt
}

func (p *ServerPlayer) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: kindPlayer, Pos: p.Transform().Position}
}

func (p *ServerPlayer) ApplyNetworkSnapshot(engine.Snapshot) {} // authoritative: never driven
func (p *ServerPlayer) Authority() engine.Authority          { return engine.AuthorityServer }

func (p *ServerPlayer) setInput(m Msg) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.dx, p.dy = m.DX, m.DY
	p.drag = m.Drag
	p.tx, p.ty = m.TX, m.TY
}

// --- Orbiter (client decoration, time-synced) ------------------------------

// Orbiter spins around its parent. Its angle is a function of absolute wall-
// clock time rather than accumulated dt, so every client computes the same
// phase and the orbits stay in sync across windows — no network traffic for
// pure decoration.
//
// ponytail: wall clock is exact enough for a localhost demo (all processes
// share one clock); a real deployment would derive phase from a server-synced
// time instead.
type Orbiter struct {
	engine.BaseNode
	pixel  *ebiten.Image
	col    color.Color
	radius float64
	speed  float64 // radians/sec
	size   float64
}

func newOrbiter(c color.Color, radius, speed, size float64) *Orbiter {
	return engine.InitNode(&Orbiter{col: c, radius: radius, speed: speed, size: size})
}

func (o *Orbiter) Update(_ float64) {
	angle := o.speed * nowSeconds()
	o.Transform().Position = engine.Vector2{
		X: math.Cos(angle) * o.radius,
		Y: math.Sin(angle) * o.radius,
	}
}

func (o *Orbiter) Draw(screen *ebiten.Image) {
	if o.pixel == nil {
		o.pixel = filled(1, o.col)
	}

	gt := o.GlobalTransform()
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(o.size, o.size)
	op.GeoM.Translate(gt.Position.X-o.size/2, gt.Position.Y-o.size/2)
	screen.DrawImage(o.pixel, op)
}

// nowSeconds is absolute wall-clock time in seconds, shared by all processes
// on the machine, used to keep orbiter phases identical across clients.
func nowSeconds() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// --- small drawing helpers -------------------------------------------------

func filled(size int, c color.Color) *ebiten.Image {
	img := ebiten.NewImage(size, size)
	img.Fill(c)

	return img
}

// drawAt blits img centred on world position pos, offset by half its size.
func drawAt(screen, img *ebiten.Image, pos engine.Vector2, half float64) {
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(pos.X-half, pos.Y-half)
	screen.DrawImage(img, op)
}
