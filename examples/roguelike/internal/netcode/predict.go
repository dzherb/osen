package netcode

import (
	"time"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// Shared netcode tuning.
const (
	tickRate    = 30   // server simulation + broadcast Hz
	interpDelay = 0.08 // client renders this many seconds behind for smoothing

	// teleportDist is how far a remote entity's Pos may jump between two snapshots
	// before the interpolator snaps instead of lerping -- a room transition, well
	// above anything a moving body covers in one tick even under jitter, but well
	// below level.RoomW/RoomH so an actual teleport is never mistaken for a walk.
	teleportDist = 150

	maxPending = 1024 // caps the unacked-input buffer (only hit under total loss)

	// despawnMemory is how long the client remembers a despawned network id and
	// ignores late snapshots for it -- long enough to cover any UDP reorder/jitter
	// window, after which no legitimate snapshot for that id can arrive (ids are
	// never reused). Stops a reordered "snapshot after despawn" from resurrecting
	// a ghost.
	despawnMemory = 2.0 // seconds

	// staleTimeout drops a spawned entity that hasn't had a snapshot in this long --
	// a backstop for the rare case where every resend of its despawn (see the
	// server's despawnResends) was lost. Well above snapRefreshTicks (1s) so it
	// never fires on a merely-idle entity, only a truly gone one.
	staleTimeout = 5.0 // seconds

	// disconnectTimeout is how long the client waits without any datagram before
	// declaring the server gone. The server broadcasts snapshots every tick, so a
	// gap this long means a real drop (matched loosely to the server's own
	// clientTimeout).
	disconnectTimeout = 3 * time.Second
)

// stepPlayer integrates one command into a position -- the shared movement rule.
// The client predictor and the server both use it (the server via velocity +
// physics, which adds wall resolution on top), so prediction matches the server
// except right at a wall.
func stepPlayer(pos engine.Vector2, c command) engine.Vector2 {
	dir := core.Normalize(engine.Vector2{X: c.dx, Y: c.dy})

	return pos.Add(dir.Scale(c.speed * c.dt))
}

// command is one frame's movement intent: the unit the client predicts with and
// the server applies. dt is the client frame time, kept only for local replay.
// speed is the body's current speed (living Stats.Speed or ghost GhostSpeed), so
// replay after a death matches the server's ghost speed.
type command struct {
	seq    uint64
	dx, dy float64
	dt     float64
	speed  float64
}

// Reconcile error smoothing. A correction is absorbed into smoothErr (a decaying
// visual offset) so the rendered body -- and the camera that follows it -- ease to
// the authoritative position instead of snapping. Prediction itself stays on the
// true pos, so this is purely cosmetic. A correction larger than smoothSnap (a
// teleport: respawn, room transition) skips smoothing and snaps.
const (
	smoothDecay = 0.8  // per-frame bleed of the visual error (~0.15s to fade at 60fps)
	smoothSnap  = 48.0 // px: corrections above this snap rather than slide across screen

	// holdSnap is how far the server may pull a *stopped* body before the client
	// gives up holding it still and snaps. Below it, a stopped body is frozen so
	// sub-pixel reconcile corrections can't creep it backward; above it (a real
	// reposition) it snaps to the truth.
	holdSnap = 6.0
)

// inputPredictor buffers the inputs it predicts with, integrates each one
// immediately for a zero-latency position, and corrects against server snapshots
// by replaying the not-yet-acked inputs. The entity supplies the movement rule
// (step) and feeds inputs through Push.
type inputPredictor struct {
	pos       engine.Vector2
	smoothErr engine.Vector2 // decaying offset: renderPos - pos, hides reconcile snaps
	step      func(engine.Vector2, command) engine.Vector2
	seq       uint64
	pending   []command
	lastAck   uint64
}

func newInputPredictor(step func(engine.Vector2, command) engine.Vector2) inputPredictor {
	return inputPredictor{step: step}
}

// Seed hard-sets the position (spawn, wall push-out): no smoothing, the body is
// exactly here.
func (p *inputPredictor) Seed(pos engine.Vector2) {
	p.pos = pos
	p.smoothErr = engine.Vector2{}
}

// Position is the true predicted position -- the base for replay and what the
// body collides with.
func (p *inputPredictor) Position() engine.Vector2 { return p.pos }

// RenderPosition is where to draw the body: the true position plus the decaying
// reconcile error, so corrections ease in rather than jerk the camera.
func (p *inputPredictor) RenderPosition() engine.Vector2 { return p.pos.Add(p.smoothErr) }

// Push stamps the next seq on cmd, integrates it immediately, buffers it for
// replay, and returns it stamped to send to the server.
func (p *inputPredictor) Push(cmd command) command {
	p.smoothErr = p.smoothErr.Scale(smoothDecay) // bleed last correction toward zero

	p.seq++
	cmd.seq = p.seq
	p.pending = append(p.pending, cmd)

	if len(p.pending) > maxPending {
		p.pending = p.pending[len(p.pending)-maxPending:]
	}

	p.pos = p.step(p.pos, cmd)

	return cmd
}

// Reconcile rebases the prediction on an authoritative snapshot: drop every
// input the server already applied (seq <= ack), then replay the rest onto the
// confirmed position. Older-than-last acks are stale (reordered) and ignored.
func (p *inputPredictor) Reconcile(serverPos engine.Vector2, ack uint64) {
	if ack < p.lastAck {
		return
	}

	p.lastAck = ack

	kept := p.pending[:0]

	for _, c := range p.pending {
		if c.seq > ack {
			kept = append(kept, c)
		}
	}

	p.pending = kept

	pos := serverPos
	for _, c := range p.pending {
		pos = p.step(pos, c)
	}

	// Keep the rendered position continuous across the correction: the new error
	// is (where we were drawing) - (where we now are), which Push then bleeds off.
	// A big correction (teleport) snaps instead of sliding across the screen.
	render := p.RenderPosition()
	p.pos = pos
	p.smoothErr = render.Sub(pos)

	if p.smoothErr.Length() > smoothSnap {
		p.smoothErr = engine.Vector2{}
	}
}
