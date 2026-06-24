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
//   - On the client (newClientCrate, AuthorityRemote) it runs no physics;
//     NetworkInterpolator feeds the authoritative position and the crate dead-
//     reckons a little ahead of it (crateLead) along the server-reported
//     velocity, so a shoved crate leads toward where it's going instead of
//     trailing the whole network delay. It carries two orbiters purely for show.
//
// The physics lives here, in the crate, not in the server loop — adding a new
// kind of object means writing another node like this, with no change to the
// server's tick or broadcast.
type Crate struct {
	engine.BaseNode
	authority engine.Authority
	zone      *engine.CollisionShape // server only: the push-detection circle
	vel       engine.Vector2         // server only: physics velocity
	reckon    deadReckoner           // client only: extrapolation from snapshots (netcode)
	img       *ebiten.Image          // client only, lazy
}

// crateLead is how far ahead (in seconds of velocity) the client renders a crate
// -- this crate's tuning for the shared deadReckoner. Full crate prediction
// (client physics + reconciliation) is the heavier real fix.
const crateLead = 0.1

func newServerCrate(pos engine.Vector2) *Crate {
	c := engine.InitNode(&Crate{authority: engine.AuthorityServer})
	c.SetName("Crate")
	c.Transform().Position = pos

	c.zone = engine.NewCollisionShape(engine.CircleShape{Radius: pushRadius})
	c.zone.SetName("PushZone")
	c.zone.SetLayer(layerCrate)
	c.zone.SetMask(layerPlayer) // overlap only players, not other crates
	c.AddChild(c.zone)

	return c
}

func newClientCrate() engine.Synchronizable {
	c := engine.InitNode(&Crate{authority: engine.AuthorityRemote})
	c.SetName("Crate")
	c.AddChild(newOrbiter(color.RGBA{R: 255, G: 230, B: 180, A: 255}, 26, 2.0, 4))
	c.AddChild(newOrbiter(color.RGBA{R: 120, G: 80, B: 30, A: 255}, 16, -3.5, 3))

	return c
}

func (c *Crate) Update(dt float64) {
	if c.authority != engine.AuthorityServer {
		// Client: render a little ahead of the interpolated server position.
		if pos, ok := c.reckon.Position(crateLead); ok {
			c.Transform().Position = pos
		}

		return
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

// ApplyNetworkSnapshot (client) hands the interpolated position and velocity to
// the dead-reckoner; Update reads crateLead ahead of it. It doesn't move the
// transform directly, so the lead isn't overwritten each frame.
func (c *Crate) ApplyNetworkSnapshot(s engine.Snapshot) {
	c.reckon.Apply(s.Pos, engine.Vector2{X: s.Extra["vx"], Y: s.Extra["vy"]})
}

// NetworkSnapshot carries the crate's velocity in Extra so the client can
// dead-reckon a little ahead of the (delayed) position it receives.
func (c *Crate) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{
		Kind:  kindCrate,
		Pos:   c.Transform().Position,
		Extra: map[string]float64{"vx": c.vel.X, "vy": c.vel.Y},
	}
}

func (c *Crate) Authority() engine.Authority { return c.authority }

func (c *Crate) Draw(screen *ebiten.Image) {
	if c.img == nil {
		c.img = filled(28, color.RGBA{R: 200, G: 140, B: 60, A: 255})
	}

	drawAt(screen, c.img, c.GlobalTransform().Position, 14)
}
