package main

import (
	"math/rand"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"osen/engine"
)

// Condition is a named bundle of network impairments applied to incoming
// position snapshots, so you can watch interpolation cope (or visibly fail).
type Condition struct {
	Name    string
	Latency time.Duration
	Jitter  time.Duration // +/- random variance added to Latency
	Loss    float64       // 0..1 fraction of snapshots dropped
}

// presets are selected with number keys 1..len at runtime (see NetHUD).
var presets = []Condition{
	{"1: perfect (no sim)", 0, 0, 0},
	{"2: good ~50ms", 50 * time.Millisecond, 10 * time.Millisecond, 0},
	{"3: mobile ~150ms, 2% loss", 150 * time.Millisecond, 40 * time.Millisecond, 0.02},
	{"4: laggy ~400ms, 5% loss", 400 * time.Millisecond, 120 * time.Millisecond, 0.05},
	{"5: awful ~600ms, 20% loss", 600 * time.Millisecond, 250 * time.Millisecond, 0.20},
}

var presetKeys = []ebiten.Key{
	ebiten.Key1, ebiten.Key2, ebiten.Key3, ebiten.Key4, ebiten.Key5,
}

// Conditioner sits between the socket reader and the game's inbound channel.
// Control messages bypass it (always reliable); a snapshot frame (one tick's
// batch) runs the gauntlet of the active Condition: dropped on loss, otherwise
// delivered after Latency +/- Jitter. The whole frame shares one fate -- it's
// one packet -- and Jitter reorders frames, just like a real link.
//
// ponytail: one time.AfterFunc timer per delayed frame (one per tick, not per
// entity). Fine at 20Hz; swap for a single delay queue if it ever feeds
// thousands of frames per second.
type Conditioner struct {
	idx atomic.Int32 // index into presets; read by reader goroutine, set by HUD
	out chan<- Msg
}

func newConditioner(out chan<- Msg) *Conditioner {
	return &Conditioner{out: out}
}

func (c *Conditioner) current() Condition { return presets[c.idx.Load()] }

func (c *Conditioner) set(i int) {
	if i >= 0 && i < len(presets) {
		c.idx.Store(int32(i))
	}
}

// deliver applies loss + latency/jitter to a snapshot frame before forwarding
// its messages.
func (c *Conditioner) deliver(frame []Msg) {
	cond := c.current()
	if cond.Loss > 0 && rand.Float64() < cond.Loss {
		return // whole frame dropped on the simulated link
	}

	delay := cond.Latency
	if cond.Jitter > 0 {
		delay += time.Duration(rand.Int63n(int64(2*cond.Jitter))) - cond.Jitter
	}

	if delay <= 0 {
		c.flush(frame)

		return
	}

	time.AfterFunc(delay, func() { c.flush(frame) })
}

// flush forwards every message in a frame, in order.
func (c *Conditioner) flush(frame []Msg) {
	for _, m := range frame {
		c.send(m)
	}
}

// send forwards one message reliably (control messages and post-delay snapshots).
func (c *Conditioner) send(msg Msg) {
	select {
	case c.out <- msg:
	default: // inbound buffer full; drop — the game loop is behind
	}
}

// NetHUD is a Persistent global-UI node: it switches the active Condition on
// number-key presses and draws the current state plus controls. It doubles as
// a small example of a node living under SceneManager.Persistent.
type NetHUD struct {
	engine.BaseNode
	eng  *engine.Engine
	cond *Conditioner
}

func newNetHUD(eng *engine.Engine, cond *Conditioner) *NetHUD {
	h := engine.InitNode(&NetHUD{eng: eng, cond: cond})
	h.SetName("NetHUD")

	return h
}

func (h *NetHUD) Update(_ float64) {
	for i, k := range presetKeys {
		if inpututil.IsKeyJustPressed(k) {
			h.cond.set(i)
		}
	}

	// F3 toggles the engine debug overlay (FPS/TPS + per-node labels; the local
	// player shows its ping via DebugInfo), same as the showcase example.
	if inpututil.IsKeyJustPressed(ebiten.KeyF3) {
		h.eng.Debug = !h.eng.Debug
	}
}

func (h *NetHUD) Draw(screen *ebiten.Image) {
	lines := "network sim  " + h.cond.current().Name +
		"\nkeys 1-5: switch link   F3: debug   WASD/arrows: move   drag your square with the mouse" +
		"\nyellow = you (responsive local prediction), ghost = server-confirmed; gap = latency" +
		"\nshove the crates around — every client sees the same authoritative state"
	ebitenutil.DebugPrintAt(screen, lines, 8, 8)
}
