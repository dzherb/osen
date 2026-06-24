package main

import (
	"fmt"
	"image/color"
	"math"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// stepPlayer integrates one command into a position -- the player's movement
// rule, the one bit of motion logic this game owns. The client predictor and
// the server's authoritative Update both run it, so a predicted step can't
// diverge from the server by using different math.
func stepPlayer(pos engine.Vector2, c command) engine.Vector2 {
	if c.drag {
		return engine.Vector2{X: c.tx, Y: c.ty}
	}

	return engine.Vector2{
		X: pos.X + c.dx*playerSpeed*c.dt,
		Y: pos.Y + c.dy*playerSpeed*c.dt,
	}
}

// --- LocalPlayer (client: the player you control) --------------------------

// LocalPlayer reads input in its own Update and sends it to the server. The
// solid square you control sits at the local prediction (predict.Position),
// integrated from input every frame with zero latency; the node's own transform
// follows it, so the hitbox and orbiter ride that responsive position (you grab
// the square you see). The translucent ghost is the server-confirmed position
// from NetworkInterpolator (`confirmed`), a touch behind — the gap is the
// input→ack round trip.
//
// The prediction/reconciliation mechanics live in the embedded inputPredictor
// (see netcode.go); this node only reads input and draws.
type LocalPlayer struct {
	engine.BaseNode
	img, hover, ghost *ebiten.Image // created lazily on first Draw (client only)
	hitbox            *engine.CollisionShape
	out               chan<- Msg
	dragging          bool
	cursor            engine.Vector2

	predict   inputPredictor // input prediction + server reconciliation (netcode)
	confirmed engine.Vector2 // server-confirmed (interpolated) position; drawn as the ghost

	sendTimes map[uint64]float64 // input seq -> wall-clock send time, for the ping estimate
	rtt       float64            // smoothed round-trip time, seconds
}

func newLocalPlayer(out chan<- Msg) *LocalPlayer {
	p := engine.InitNode(&LocalPlayer{
		out:       out,
		predict:   newInputPredictor(stepPlayer),
		sendTimes: map[uint64]float64{},
	})
	p.SetName("You")

	p.hitbox = engine.NewCollisionShape(engine.RectShape{HalfWidth: 12, HalfHeight: 12})
	p.hitbox.SetName("Hitbox")
	p.AddChild(p.hitbox)
	p.AddChild(newOrbiter(color.RGBA{R: 255, G: 255, B: 255, A: 255}, 22, 3.0, 5))

	return p
}

// DebugInfo labels the player in the F3 overlay with its measured ping and how
// far the server-confirmed ghost trails the responsive square (the visible cost
// of latency). The optional engine.DebugInfoer capability — see debug.go.
func (p *LocalPlayer) DebugInfo() string {
	lag := p.confirmed.Sub(p.Transform().Position).Length()

	return fmt.Sprintf("You  ping %.0f ms  lag %.0f px", p.rtt*1000, lag)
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

	if p.dragging && !engine.IsActionPressed(actionGrab) {
		p.dragging = false
	}

	// Hand this frame's input to the predictor: it integrates immediately (the
	// responsive square) and buffers for replay; send the stamped command on.
	cmd := p.predict.Push(p.readInput(dt))
	p.Transform().Position = p.predict.Position()
	p.send(cmd)
}

// ApplyNetworkSnapshot stores the interpolated server position for the ghost
// rather than moving the node: the transform follows the local prediction, so
// the controllable square (and its hitbox/orbiter) stays responsive.
func (p *LocalPlayer) ApplyNetworkSnapshot(s engine.Snapshot) {
	p.confirmed = s.Pos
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

	gt := p.GlobalTransform() // == predicted: where the responsive square lives

	// Ghost = server-confirmed (interpolated, a touch behind); solid = the
	// responsive prediction you control. They sit on top of each other on a
	// perfect link and pull apart as you crank the presets (keys 1-5). Draw the
	// ghost first so the square you control stays on top.
	if p.confirmed.Sub(gt.Position).Length() > 2 {
		drawAt(screen, p.ghost, p.confirmed, 12)
	}

	body := p.img
	if p.hitbox.IsHovered() || p.dragging {
		body = p.hover
	}

	drawAt(screen, body, gt.Position, 12)
}

// reconcile is the node's bridge from an incoming snapshot to its predictor,
// called from the client's message pump (same goroutine as Update). The
// drop-acked/replay mechanics are in inputPredictor; here we just forward, keep
// the transform on the corrected position, and update the ping estimate.
func (p *LocalPlayer) reconcile(serverPos engine.Vector2, ack uint64) {
	p.predict.Reconcile(serverPos, ack)
	p.Transform().Position = p.predict.Position()
	p.measurePing(ack)
}

// measurePing turns the acked input seq into a round-trip time: the gap between
// sending that input and seeing it confirmed. Stale acks were already pruned
// from sendTimes (a reordered snapshot finds nothing), so they don't corrupt it.
func (p *LocalPlayer) measurePing(ack uint64) {
	sent, ok := p.sendTimes[ack]
	if !ok {
		return
	}

	const smooth = 0.2 // EMA so the jitter presets don't make the readout flicker

	sample := nowSeconds() - sent
	if p.rtt == 0 {
		p.rtt = sample
	} else {
		p.rtt += (sample - p.rtt) * smooth
	}

	for seq := range p.sendTimes {
		if seq <= ack {
			delete(p.sendTimes, seq)
		}
	}
}

// readInput maps this frame's keyboard/mouse into a movement command -- the
// game-side input mapping, with no network concerns (the predictor stamps the
// sequence number and the wire format is built in send).
func (p *LocalPlayer) readInput(dt float64) command {
	if p.dragging {
		return command{drag: true, tx: p.cursor.X, ty: p.cursor.Y, dt: dt}
	}

	var dx, dy float64

	if engine.IsActionPressed(actionLeft) {
		dx--
	}

	if engine.IsActionPressed(actionRight) {
		dx++
	}

	if engine.IsActionPressed(actionUp) {
		dy--
	}

	if engine.IsActionPressed(actionDown) {
		dy++
	}

	return command{dx: dx, dy: dy, dt: dt}
}

func (p *LocalPlayer) send(c command) {
	p.sendTimes[c.seq] = nowSeconds() // for the ping estimate (matched on ack)

	// Report our own measured ping so the server can echo it to other clients,
	// which is the only way they can show this player's latency.
	msg := Msg{
		T: msgTypeInput, Seq: c.seq,
		DX: c.dx, DY: c.dy, Drag: c.drag, TX: c.tx, TY: c.ty,
		Ping: p.rtt,
	}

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
	img  *ebiten.Image
	ping float64 // peer's ping, relayed by the server (Extra["ping"])
}

func newRemotePlayer() engine.Synchronizable {
	p := engine.InitNode(&RemotePlayer{})
	p.SetName("Peer")
	p.AddChild(newOrbiter(color.RGBA{R: 200, G: 220, B: 255, A: 255}, 22, 3.0, 5))

	return p
}

func (p *RemotePlayer) ApplyNetworkSnapshot(s engine.Snapshot) {
	p.Transform().Position = s.Pos
	p.ping = s.Extra["ping"]
}

// DebugInfo shows the peer's ping (relayed by the server) in the F3 overlay.
func (p *RemotePlayer) DebugInfo() string {
	return fmt.Sprintf("Peer  ping %.0f ms", p.ping*1000)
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
	seq    uint64  // latest input seq received (under mu)
	ping   float64 // client's self-reported ping (under mu)

	applied uint64  // seq applied in the last Update; sim-goroutine only
	pingOut float64 // ping echoed in snapshots; sim-goroutine only
}

func newServerPlayer(pos engine.Vector2) *ServerPlayer {
	p := engine.InitNode(&ServerPlayer{})
	p.SetName("Player")
	p.Transform().Position = pos

	hitbox := engine.NewCollisionShape(engine.RectShape{HalfWidth: 12, HalfHeight: 12})
	hitbox.SetName("Hitbox")
	hitbox.SetLayer(layerPlayer)
	hitbox.SetMask(0) // players don't react to anything; crates read the overlap
	p.AddChild(hitbox)

	return p
}

func (p *ServerPlayer) Update(dt float64) {
	p.mu.Lock()
	cmd := command{seq: p.seq, dx: p.dx, dy: p.dy, drag: p.drag, tx: p.tx, ty: p.ty, dt: dt}
	ping := p.ping
	p.mu.Unlock()

	p.applied = cmd.seq // ack: the client may drop and replay past this
	p.pingOut = ping    // copied under the lock above, read by NetworkSnapshot (sim)
	t := p.Transform()
	t.Position = stepPlayer(t.Position, cmd)
}

// NetworkSnapshot carries the last applied input seq in Extra["ack"] (for the
// client's reconciliation) and the player's reported ping in Extra["ping"] (so
// other clients can show this player's latency).
func (p *ServerPlayer) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{
		Kind:  kindPlayer,
		Pos:   p.Transform().Position,
		Extra: map[string]float64{"ack": float64(p.applied), "ping": p.pingOut},
	}
}

func (p *ServerPlayer) ApplyNetworkSnapshot(engine.Snapshot) {} // authoritative: never driven
func (p *ServerPlayer) Authority() engine.Authority          { return engine.AuthorityServer }

func (p *ServerPlayer) setInput(m Msg) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.dx, p.dy = m.DX, m.DY
	p.drag = m.Drag
	p.tx, p.ty = m.TX, m.TY
	p.seq = m.Seq
	p.ping = m.Ping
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
	o := engine.InitNode(&Orbiter{col: c, radius: radius, speed: speed, size: size})
	o.SetName("Orbiter")

	return o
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
