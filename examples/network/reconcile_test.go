package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/engine"
)

func TestStepPlayer(t *testing.T) {
	t.Parallel()

	// Keyboard: integrate direction * speed * dt from the current position.
	got := stepPlayer(engine.Vector2{X: 10}, command{dx: 1, dy: -1, dt: 0.1})
	assert.InDelta(t, 10+playerSpeed*0.1, got.X, 1e-9)
	assert.InDelta(t, -playerSpeed*0.1, got.Y, 1e-9)

	// Drag: snap straight to the target, ignoring the prior position.
	got = stepPlayer(engine.Vector2{X: 10, Y: 10}, command{drag: true, tx: 5, ty: 7})
	assert.Equal(t, engine.Vector2{X: 5, Y: 7}, got)
}

func TestInputPredictorReplaysUnacked(t *testing.T) {
	t.Parallel()

	p := newInputPredictor(stepPlayer)
	p.Push(command{dx: 1, dt: 0.1}) // seq 1
	p.Push(command{dx: 1, dt: 0.1}) // seq 2
	p.Push(command{dx: 1, dt: 0.1}) // seq 3

	// Server confirms position (100,0) having applied through seq 2.
	p.Reconcile(engine.Vector2{X: 100}, 2)

	// Only seq 3 survives, replayed onto the confirmed position.
	require.Len(t, p.pending, 1)
	assert.Equal(t, uint64(3), p.pending[0].seq)
	assert.InDelta(t, 100+playerSpeed*0.1, p.Position().X, 1e-9)
}

func TestInputPredictorIgnoresReorderedSnapshot(t *testing.T) {
	t.Parallel()

	p := newInputPredictor(stepPlayer)
	p.Push(command{dx: 1, dt: 0.1})
	p.Push(command{dx: 1, dt: 0.1})
	p.Push(command{dx: 1, dt: 0.1})

	p.Reconcile(engine.Vector2{X: 100}, 2)
	want := p.Position()

	// A stale snapshot (older ack) arrives out of order: it must not rebase the
	// prediction backward -- that was the back-and-forth shake under jitter.
	p.Reconcile(engine.Vector2{X: 0}, 1)

	assert.Equal(t, want, p.Position())
	assert.Equal(t, uint64(2), p.lastAck)
}

func TestInputPredictorFullAckConvergesToServer(t *testing.T) {
	t.Parallel()

	p := newInputPredictor(stepPlayer)
	p.Push(command{dx: 1, dt: 0.1})
	p.Push(command{dx: 1, dt: 0.1})

	// Everything acked: no replay, prediction equals the server position exactly.
	p.Reconcile(engine.Vector2{X: 42, Y: 7}, 2)

	assert.Empty(t, p.pending)
	assert.Equal(t, engine.Vector2{X: 42, Y: 7}, p.Position())
}

func TestDeadReckoner(t *testing.T) {
	t.Parallel()

	var d deadReckoner

	// No snapshot yet: not ready, so a caller holds its spawn position.
	_, ok := d.Position(crateLead)
	assert.False(t, ok)

	// After a snapshot, render crateLead seconds ahead along the velocity.
	d.Apply(engine.Vector2{X: 100, Y: 50}, engine.Vector2{X: 200, Y: -100})

	pos, ok := d.Position(crateLead)
	require.True(t, ok)
	assert.InDelta(t, 100+200*crateLead, pos.X, 1e-9)
	assert.InDelta(t, 50-100*crateLead, pos.Y, 1e-9)
}
