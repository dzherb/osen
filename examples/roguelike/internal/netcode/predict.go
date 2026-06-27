package netcode

import (
	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// Shared netcode tuning.
const (
	tickRate    = 30   // server simulation + broadcast Hz
	interpDelay = 0.08 // client renders this many seconds behind for smoothing

	maxPending = 1024 // caps the unacked-input buffer (only hit under total loss)

	// despawnMemory is how long the client remembers a despawned network id and
	// ignores late snapshots for it -- long enough to cover any UDP reorder/jitter
	// window, after which no legitimate snapshot for that id can arrive (ids are
	// never reused). Stops a reordered "snapshot after despawn" from resurrecting
	// a ghost.
	despawnMemory = 2.0 // seconds
)

// stepPlayer integrates one command into a position -- the shared movement rule.
// The client predictor and the server both use it (the server via velocity +
// physics, which adds wall resolution on top), so prediction matches the server
// except right at a wall.
func stepPlayer(pos engine.Vector2, c command) engine.Vector2 {
	dir := core.Normalize(engine.Vector2{X: c.dx, Y: c.dy})

	return pos.Add(dir.Scale(player.DefaultStats.Speed * c.dt))
}

// command is one frame's movement intent: the unit the client predicts with and
// the server applies. dt is the client frame time, kept only for local replay.
type command struct {
	seq    uint64
	dx, dy float64
	dt     float64
}

// inputPredictor buffers the inputs it predicts with, integrates each one
// immediately for a zero-latency position, and corrects against server snapshots
// by replaying the not-yet-acked inputs. The entity supplies the movement rule
// (step) and feeds inputs through Push.
type inputPredictor struct {
	pos     engine.Vector2
	step    func(engine.Vector2, command) engine.Vector2
	seq     uint64
	pending []command
	lastAck uint64
}

func newInputPredictor(step func(engine.Vector2, command) engine.Vector2) inputPredictor {
	return inputPredictor{step: step}
}

func (p *inputPredictor) Seed(pos engine.Vector2)  { p.pos = pos }
func (p *inputPredictor) Position() engine.Vector2 { return p.pos }

// Push stamps the next seq on cmd, integrates it immediately, buffers it for
// replay, and returns it stamped to send to the server.
func (p *inputPredictor) Push(cmd command) command {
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

	p.pos = pos
}
