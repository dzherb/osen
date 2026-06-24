package main

import "osen/engine"

// This file holds the reusable client-side netcode, kept out of the game
// entities so a node like LocalPlayer or Crate reads mostly as game logic. An
// entity embeds one of these behaviors and supplies only the game-specific bits
// (its movement rule, its inputs, its tuning); it never tracks sequence numbers,
// input buffers, acks, or extrapolation bookkeeping itself.

// maxPending caps the unacked-input buffer. Only reached if acks stop entirely
// (e.g. 100% loss), where the demo is unplayable anyway; it just bounds memory.
//
// ponytail: dropping the oldest under that cap technically corrupts the replay
// base, but it can't happen while any snapshot gets through.
const maxPending = 1024

// command is one frame's movement intent, the unit the client predicts with and
// the server applies. dt is the client frame time, kept only for local replay --
// the server integrates at its own tick rate and never sees it.
type command struct {
	seq    uint64
	dx, dy float64
	drag   bool
	tx, ty float64
	dt     float64
}

// inputPredictor is the client netcode behind a locally-controlled entity: it
// buffers the inputs it predicts with, integrates each one immediately for a
// zero-latency position, and corrects that position against server snapshots by
// replaying the not-yet-acked inputs. The entity supplies the movement rule
// (step) and feeds inputs through Push; everything else is hidden here.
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

// Seed sets the starting position (e.g. the spawn point).
func (p *inputPredictor) Seed(pos engine.Vector2) { p.pos = pos }

// Position is the current predicted position.
func (p *inputPredictor) Position() engine.Vector2 { return p.pos }

// Push stamps the next sequence number on cmd, integrates it immediately, keeps
// it for replay, and returns it stamped so the caller can send it to the server.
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
// input the server has already applied (seq <= ack), then replay the rest onto
// the confirmed position. The prediction is re-derived from server truth every
// snapshot — exact under loss and jitter — rather than eased toward it.
//
// ack is monotonic (the server applies ever-higher seqs), so a snapshot with an
// older ack is reordered/stale; rebasing on it would snap the position back to
// an earlier server state and then forward again (the back-and-forth shake), so
// it is ignored.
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

// deadReckoner renders a remote, server-driven entity a little ahead of the
// position it last heard about, along the velocity reported with it -- light
// extrapolation that hides some network delay. The entity feeds snapshots
// through Apply and reads Position; it keeps no base/velocity/started state of
// its own.
type deadReckoner struct {
	base   engine.Vector2
	vel    engine.Vector2
	seeded bool
}

// Apply records the latest authoritative position and velocity.
func (d *deadReckoner) Apply(pos, vel engine.Vector2) {
	d.base, d.vel, d.seeded = pos, vel, true
}

// Position returns where to render, lead seconds ahead of base along vel. The
// bool is false until the first Apply, so a freshly spawned entity can hold its
// spawn position instead of snapping to the origin.
//
// ponytail: open-loop extrapolation, capped only by how slow the entity moves.
// It overshoots briefly when velocity flips or drops a tick before the client
// hears about it; the next snapshot corrects it.
func (d *deadReckoner) Position(lead float64) (engine.Vector2, bool) {
	if !d.seeded {
		return engine.Vector2{}, false
	}

	return d.base.Add(d.vel.Scale(lead)), true
}
