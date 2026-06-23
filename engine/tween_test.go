package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTweenFloatParallel(t *testing.T) {
	t.Parallel()

	tw := NewTween()

	var a, b float64

	tw.Float(&a, 10, 1)
	tw.Float(&b, 20, 1) // no Then -> runs alongside

	tw.Update(0.5)
	assert.InDelta(t, 5, a, 1e-9)
	assert.InDelta(t, 10, b, 1e-9)
	assert.False(t, tw.IsFinished())

	tw.Update(0.5)
	assert.InDelta(t, 10, a, 1e-9)
	assert.InDelta(t, 20, b, 1e-9)
	assert.True(t, tw.IsFinished())

	tw.Update(1) // stays finished, no further writes
	assert.InDelta(t, 10, a, 1e-9)
}

func TestTweenThenSequences(t *testing.T) {
	t.Parallel()

	tw := NewTween()

	var a float64

	tw.Float(&a, 10, 1)
	tw.Then().Float(&a, 0, 1) // captures from=10 only when it starts

	tw.Update(1)
	assert.InDelta(t, 10, a, 1e-9) // first track landed; second not moving yet

	tw.Update(0.5)
	assert.InDelta(t, 5, a, 1e-9) // halfway 10 -> 0
	assert.False(t, tw.IsFinished())

	tw.Update(0.5)
	assert.InDelta(t, 0, a, 1e-9)
	assert.True(t, tw.IsFinished())
}

func TestTweenVec2(t *testing.T) {
	t.Parallel()

	tw := NewTween()
	p := Vector2{}
	tw.Vec2(&p, Vector2{X: 10, Y: 20}, 1)

	tw.Update(0.5)
	assert.InDelta(t, 5, p.X, 1e-9)
	assert.InDelta(t, 10, p.Y, 1e-9)
}

func TestTweenEasingEndpoints(t *testing.T) {
	t.Parallel()

	for _, e := range []EaseFunc{
		EaseLinear, EaseInQuad, EaseOutQuad, EaseInOutQuad, EaseOutCubic, EaseOutBack,
	} {
		assert.InDelta(t, 0, e(0), 1e-9)
		assert.InDelta(t, 1, e(1), 1e-9)
	}
}

func TestTweenLoopNeverFinishes(t *testing.T) {
	t.Parallel()

	tw := NewTween()
	tw.Loop = true

	var a float64

	tw.Float(&a, 10, 1)

	tw.Update(0.5)
	assert.InDelta(t, 5, a, 1e-9)

	tw.Update(0.7) // 1.2 -> lands 10, then wraps with 0.2 carried
	assert.False(t, tw.IsFinished())
}

func TestTweenAutoFree(t *testing.T) {
	t.Parallel()

	tw := NewTween()
	tw.AutoFree = true

	var a float64

	tw.Float(&a, 1, 1)

	tw.Update(1)
	assert.True(t, tw.IsFinished())
	assert.True(t, tw.IsQueuedForFree())
}

func TestTweenCallAfterThen(t *testing.T) {
	t.Parallel()

	tw := NewTween()

	var a float64

	calls := 0

	tw.Float(&a, 10, 1).Then().Call(func() { calls++ })

	tw.Update(0.5)
	assert.Equal(t, 0, calls) // the float is still running
	assert.False(t, tw.IsFinished())

	tw.Update(0.5) // float lands and the call fires on the same frame
	assert.InDelta(t, 10, a, 1e-9)
	assert.Equal(t, 1, calls)
	assert.True(t, tw.IsFinished())

	tw.Update(1) // finished: no more firing
	assert.Equal(t, 1, calls)
}

func TestTweenCallImmediate(t *testing.T) {
	t.Parallel()

	tw := NewTween()
	fired := false

	tw.Call(func() { fired = true })

	tw.Update(0.016)
	assert.True(t, fired)
	assert.True(t, tw.IsFinished())
}

func TestTweenCallFiresEachLoop(t *testing.T) {
	t.Parallel()

	tw := NewTween()
	tw.Loop = true

	var v float64

	calls := 0

	tw.Float(&v, 1, 1).Then().Call(func() { calls++ })

	tw.Update(1) // cycle 1 ends: call fires, tween wraps
	assert.Equal(t, 1, calls)

	tw.Update(1) // cycle 2 ends
	assert.Equal(t, 2, calls)
}
