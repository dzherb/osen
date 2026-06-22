package engine

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

// --- Vector2 ---

func TestVector2Ops(t *testing.T) {
	t.Parallel()

	a, b := Vector2{3, 4}, Vector2{1, 2}
	assert.Equal(t, Vector2{4, 6}, a.Add(b))
	assert.Equal(t, Vector2{2, 2}, a.Sub(b))
	assert.Equal(t, Vector2{6, 8}, a.Scale(2))
	assert.InDelta(t, 5.0, a.Length(), 1e-9)
}

func TestVector2Lerp(t *testing.T) {
	t.Parallel()

	a, b := Vector2{0, 0}, Vector2{10, 20}
	assert.Equal(t, a, a.Lerp(b, 0))
	assert.Equal(t, b, a.Lerp(b, 1))
	assert.Equal(t, Vector2{5, 10}, a.Lerp(b, 0.5))
}

// --- Transform ---

func TestNewTransformIsIdentity(t *testing.T) {
	t.Parallel()

	tr := NewTransform()
	p := Vector2{3, 7}
	assert.Equal(t, p, tr.Apply(p))
	assert.Equal(t, p, tr.Unapply(p))
}

func TestTransformApplyTranslation(t *testing.T) {
	t.Parallel()

	tr := NewTransform()
	tr.Position = Vector2{5, 10}
	assert.Equal(t, Vector2{5, 10}, tr.Apply(Vector2{0, 0}))
}

func TestTransformApplyRotation(t *testing.T) {
	t.Parallel()

	tr := NewTransform()
	tr.Rotation = math.Pi / 2
	got := tr.Apply(Vector2{1, 0})
	assert.InDelta(t, 0.0, got.X, 1e-9)
	assert.InDelta(t, 1.0, got.Y, 1e-9)
}

func TestTransformUnapplyRoundtrip(t *testing.T) {
	t.Parallel()

	tr := Transform{
		Position: Vector2{3, -4},
		Rotation: math.Pi / 6,
		Scale:    Vector2{2, 3},
	}
	p := Vector2{7, 11}
	got := tr.Unapply(tr.Apply(p))
	assert.InDelta(t, p.X, got.X, 1e-9)
	assert.InDelta(t, p.Y, got.Y, 1e-9)
}

func TestTransformCombine(t *testing.T) {
	t.Parallel()

	parent := NewTransform()
	parent.Position = Vector2{10, 0}
	child := NewTransform()
	child.Position = Vector2{5, 0}
	assert.Equal(t, Vector2{15, 0}, parent.Combine(child).Position)
}

// --- Rect / Shape ---

func TestRectIntersects(t *testing.T) {
	t.Parallel()

	r := Rect{Min: Vector2{0, 0}, Max: Vector2{10, 10}}
	assert.True(t, r.Intersects(Rect{Min: Vector2{5, 5}, Max: Vector2{15, 15}}))
	assert.True(t, r.Intersects(Rect{Min: Vector2{10, 10}, Max: Vector2{20, 20}})) // touching edge
	assert.False(t, r.Intersects(Rect{Min: Vector2{11, 0}, Max: Vector2{20, 10}}))
}

func TestRectShape(t *testing.T) {
	t.Parallel()

	s := RectShape{HalfWidth: 5, HalfHeight: 3}
	aabb := s.AABB()
	assert.Equal(t, Vector2{-5, -3}, aabb.Min)
	assert.Equal(t, Vector2{5, 3}, aabb.Max)
	assert.True(t, s.Contains(Vector2{0, 0}))
	assert.True(t, s.Contains(Vector2{5, 3})) // edge
	assert.False(t, s.Contains(Vector2{6, 0}))
}

func TestCircleShape(t *testing.T) {
	t.Parallel()

	s := CircleShape{Radius: 5}
	aabb := s.AABB()
	assert.Equal(t, Vector2{-5, -5}, aabb.Min)
	assert.Equal(t, Vector2{5, 5}, aabb.Max)
	assert.True(t, s.Contains(Vector2{0, 0}))
	assert.True(t, s.Contains(Vector2{3, 4}))  // 3²+4²=25, on circumference
	assert.False(t, s.Contains(Vector2{4, 4})) // 4²+4²=32 > 25
}
