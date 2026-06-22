package engine

import "math"

// Vector2 is used everywhere: node positions, velocities, cursor coordinates.
type Vector2 struct {
	X, Y float64
}

func (v Vector2) Add(o Vector2) Vector2   { return Vector2{v.X + o.X, v.Y + o.Y} }
func (v Vector2) Sub(o Vector2) Vector2   { return Vector2{v.X - o.X, v.Y - o.Y} }
func (v Vector2) Scale(s float64) Vector2 { return Vector2{v.X * s, v.Y * s} }
func (v Vector2) Length() float64         { return math.Hypot(v.X, v.Y) }

// Lerp linearly interpolates from v to o; t=0 returns v, t=1 returns o.
func (v Vector2) Lerp(o Vector2, t float64) Vector2 {
	return Vector2{
		X: v.X + (o.X-v.X)*t,
		Y: v.Y + (o.Y-v.Y)*t,
	}
}
