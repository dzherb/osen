package main

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// Crate is one node type that plays two roles, selected by its Authority:
//
//   - On the server (newServerCrate, AuthorityServer) it owns its own physics:
//     Update reads the players overlapping its push zone via the collision
//     system and shoves itself away from them, then integrates and bounces.
//   - On the client (newClientCrate, AuthorityRemote) Update does nothing; the
//     position is driven by NetworkInterpolator, and it carries two orbiters
//     purely for show.
//
// The physics lives here, in the crate, not in the server loop — adding a new
// kind of object means writing another node like this, with no change to the
// server's tick or broadcast.
type Crate struct {
	engine.BaseNode
	authority engine.Authority
	zone      *engine.CollisionShape // server only: the push-detection circle
	vel       engine.Vector2         // server only
	img       *ebiten.Image          // client only, lazy
}

func newServerCrate(pos engine.Vector2) *Crate {
	c := engine.InitNode(&Crate{authority: engine.AuthorityServer})
	c.Transform().Position = pos

	c.zone = engine.NewCollisionShape(engine.CircleShape{Radius: pushRadius})
	c.zone.SetLayer(layerCrate)
	c.zone.SetMask(layerPlayer) // overlap only players, not other crates
	c.AddChild(c.zone)

	return c
}

func newClientCrate() engine.Synchronizable {
	c := engine.InitNode(&Crate{authority: engine.AuthorityRemote})
	c.AddChild(newOrbiter(color.RGBA{R: 255, G: 230, B: 180, A: 255}, 26, 2.0, 4))
	c.AddChild(newOrbiter(color.RGBA{R: 120, G: 80, B: 30, A: 255}, 16, -3.5, 3))

	return c
}

func (c *Crate) Update(dt float64) {
	if c.authority != engine.AuthorityServer {
		return // client crates are driven by interpolation, not simulated
	}

	t := c.Transform()

	for _, other := range c.zone.CollidingWith() {
		d := t.Position.Sub(other.GlobalTransform().Position)

		dist := d.Length()
		if dist > 0 && dist < pushRadius {
			falloff := (pushRadius - dist) / pushRadius
			c.vel = c.vel.Add(d.Scale(pushForce * falloff / dist * dt))
		}
	}

	t.Position = t.Position.Add(c.vel.Scale(dt))
	c.vel = c.vel.Scale(crateDamp)

	t.Position.X, c.vel.X = bounce(t.Position.X, c.vel.X, screenW)
	t.Position.Y, c.vel.Y = bounce(t.Position.Y, c.vel.Y, screenH)
}

// bounce keeps p within [0,limit], inverting velocity v on contact.
func bounce(p, v, limit float64) (float64, float64) {
	switch {
	case p < 0:
		return 0, -v
	case p > limit:
		return limit, -v
	default:
		return p, v
	}
}

func (c *Crate) ApplyNetworkSnapshot(s engine.Snapshot) {
	c.Transform().Position = s.Pos
}

func (c *Crate) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{Kind: kindCrate, Pos: c.Transform().Position}
}

func (c *Crate) Authority() engine.Authority { return c.authority }

func (c *Crate) Draw(screen *ebiten.Image) {
	if c.img == nil {
		c.img = filled(28, color.RGBA{R: 200, G: 140, B: 60, A: 255})
	}

	drawAt(screen, c.img, c.GlobalTransform().Position, 14)
}
