package main

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// LocalPlayer reads keyboard and mouse input from its own Update and sends it
// to the server via an outbound channel. Its rendered position is driven by
// NetworkInterpolator (server-authoritative), so you'll see the round-trip +
// interpolation delay between your input and the result on screen.
//
// When dragging with the mouse, a ghost square marks the cursor so the lag gap
// is immediately visible: the solid square is where the server confirmed you
// are; the ghost is where your pointer is right now.
type LocalPlayer struct {
	engine.BaseNode
	img      *ebiten.Image
	ghost    *ebiten.Image // translucent, drawn at cursor while dragging
	out      chan<- Msg
	dragging bool
	cursor   engine.Vector2 // updated in Update, read in Draw
}

func newLocalPlayer(out chan<- Msg) *LocalPlayer {
	img := ebiten.NewImage(24, 24)
	img.Fill(color.RGBA{R: 255, G: 220, B: 60, A: 255})

	ghost := ebiten.NewImage(24, 24)
	ghost.Fill(color.RGBA{R: 155, G: 120, B: 30, A: 70})

	return engine.InitNode(&LocalPlayer{img: img, ghost: ghost, out: out})
}

func (p *LocalPlayer) Update(_ float64) {
	cx, cy := ebiten.CursorPosition()
	p.cursor = engine.Vector2{X: float64(cx), Y: float64(cy)}
	p.dragging = ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)

	var msg Msg
	if p.dragging {
		msg = Msg{T: msgTypeInput, Drag: true, TX: p.cursor.X, TY: p.cursor.Y}
	} else {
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

		msg = Msg{T: msgTypeInput, DX: dx, DY: dy}
	}

	select {
	case p.out <- msg:
	default: // write goroutine busy; drop this frame's input rather than stall Update
	}
}

func (p *LocalPlayer) ApplyNetworkSnapshot(s engine.Snapshot) {
	p.Transform().Position = s.Pos
}

func (p *LocalPlayer) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Pos: p.Transform().Position}
}

func (p *LocalPlayer) Authority() engine.Authority { return engine.AuthorityRemote }

func (p *LocalPlayer) Draw(screen *ebiten.Image) {
	gt := p.GlobalTransform()
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(gt.Position.X-12, gt.Position.Y-12)
	screen.DrawImage(p.img, op)

	// Ghost cursor: solid square = server-confirmed position, ghost = where
	// the pointer actually is. The gap between them is the visible latency
	// (RTT + interpDelay). On localhost this is mostly the interpDelay (~75ms).
	if p.dragging {
		op2 := &ebiten.DrawImageOptions{}
		op2.GeoM.Translate(p.cursor.X-12, p.cursor.Y-12)
		screen.DrawImage(p.ghost, op2)
	}
}

// RemotePlayer is a passive node: no Update logic, position comes entirely
// from NetworkInterpolator.ApplyNetworkSnapshot each frame.
type RemotePlayer struct {
	engine.BaseNode
	img *ebiten.Image
}

func newRemotePlayer() *RemotePlayer {
	img := ebiten.NewImage(24, 24)
	img.Fill(color.RGBA{R: 80, G: 160, B: 255, A: 255})

	return engine.InitNode(&RemotePlayer{img: img})
}

func (p *RemotePlayer) ApplyNetworkSnapshot(s engine.Snapshot) {
	p.Transform().Position = s.Pos
}

func (p *RemotePlayer) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Pos: p.Transform().Position}
}

func (p *RemotePlayer) Authority() engine.Authority { return engine.AuthorityRemote }

func (p *RemotePlayer) Draw(screen *ebiten.Image) {
	gt := p.GlobalTransform()
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(gt.Position.X-12, gt.Position.Y-12)
	screen.DrawImage(p.img, op)
}
