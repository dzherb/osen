package enemy

import (
	"image/color"
	"math"
	"math/rand"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

const (
	bloodCount    = 9
	bloodLife     = 0.45 // seconds
	bloodSize     = 4 * core.Scale
	bloodSpeedMin = 120 * core.Scale
	bloodSpeedMax = 320 * core.Scale
	bloodSpread   = 1.4            // total cone (radians) around the hit direction
	bloodDamp     = 0.88           // per-frame velocity decay
	bloodLift     = 8 * core.Scale // world units the spray floats above the floor, for reflections
)

var bloodColor = color.RGBA{R: 200, G: 25, B: 25, A: 255} //nolint:gochecknoglobals

// bloodParticle is one fleck: an offset from the burst origin, its velocity, and
// remaining life. Plain data the burst advances and draws -- not a node, so a
// spray is one tree node, not a dozen.
type bloodParticle struct {
	off  engine.Vector2
	vel  engine.Vector2
	life float64
}

// BloodBurst is a one-shot cosmetic: a spray of flecks from a hit, flung in a
// cone around the blow and scaled by how hard it landed. Gameplay spawns it like
// any node -- parent.AddChild(NewBloodBurst(...)) -- and because it's a OneShot
// Synchronizable the network layer replicates its birth once; each client then
// runs its own spray. Identical in single-player and co-op, with no effect/emit
// plumbing: it's just a node that happens to know how to be reborn from a
// snapshot. Headless (the server) makes no flecks; it only carries the spawn
// params and expires on the same timer.
//
// ponytail: hand-rolled spray rather than engine Tween -- particles need
// velocity damping, which Tween's linear interpolation doesn't model.
type BloodBurst struct {
	engine.BaseNode

	dir       engine.Vector2
	intensity float64
	particles []bloodParticle
	age       float64
}

// NewBloodBurst is the authoritative spawn (single-player + server): add it as
// the bleeding enemy's child -- enemy.AddChild(NewBloodBurst(...)) -- so the
// spray rides the body as the knockback slides it. dir is the hit direction,
// intensity scales the burst (a harder hit bleeds more).
func NewBloodBurst(dir engine.Vector2, intensity float64) *BloodBurst {
	b := engine.InitNode(&BloodBurst{dir: dir, intensity: math.Max(intensity, 1)})
	b.SetZIndex(core.ZBlood)
	b.SetName("Blood")

	return b
}

// Ready generates the flecks from the seeded dir/intensity. Skipped on the
// headless server: it keeps no visuals, just lives out bloodLife so its spawn is
// broadcast before it expires.
func (b *BloodBurst) Ready() {
	if core.Headless {
		return
	}

	base := math.Atan2(b.dir.Y, b.dir.X)
	count := int(math.Round(bloodCount * b.intensity))

	b.particles = make([]bloodParticle, count)
	for i := range b.particles {
		angle := base + (rand.Float64()-0.5)*bloodSpread
		speed := bloodSpeedMin + rand.Float64()*(bloodSpeedMax-bloodSpeedMin)
		b.particles[i] = bloodParticle{
			vel:  engine.Vector2{X: math.Cos(angle) * speed, Y: math.Sin(angle) * speed},
			life: bloodLife,
		}
	}
}

func (b *BloodBurst) Update(dt float64) {
	b.age += dt
	if b.age >= bloodLife {
		b.QueueFree() // deterministic lifetime: the server and every client expire together

		return
	}

	for i := range b.particles {
		p := &b.particles[i]
		p.life -= dt
		p.off = p.off.Add(p.vel.Scale(dt))
		p.vel = p.vel.Scale(bloodDamp)
	}
}

func (b *BloodBurst) Draw(screen *ebiten.Image) {
	gt := b.GlobalTransform() // screen space during the camera's DrawTree
	img := bloodImage()
	w, h := img.Bounds().Dx(), img.Bounds().Dy()

	for i := range b.particles {
		p := &b.particles[i]
		if p.life <= 0 {
			continue
		}

		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(-float64(w)/2, -float64(h)/2) // center pivot
		op.GeoM.Scale(gt.Scale.X, gt.Scale.Y)
		op.GeoM.Translate(gt.Position.X+p.off.X*gt.Scale.X, gt.Position.Y+p.off.Y*gt.Scale.Y)
		op.ColorScale.ScaleAlpha(float32(p.life / bloodLife)) // fade out over life
		screen.DrawImage(img, op)
	}
}

// EachReflection implements core.Reflective: one mirror piece per live fleck,
// at the same screen position Draw places it (burst origin + scaled offset),
// fading with its life. No-op on a headless server (no particles built).
func (b *BloodBurst) EachReflection(emit func(core.Reflection)) {
	gt := b.GlobalTransform()
	img := bloodImage()

	for i := range b.particles {
		p := &b.particles[i]
		if p.life <= 0 {
			continue
		}

		emit(core.Reflection{
			Image: img,
			Transform: engine.Transform{
				Position: engine.Vector2{
					X: gt.Position.X + p.off.X*gt.Scale.X,
					Y: gt.Position.Y + p.off.Y*gt.Scale.Y,
				},
				Scale: gt.Scale,
			},
			Origin: engine.CenterOrigin(img),
			Alpha:  p.life / bloodLife,
			Lift:   bloodLift,
		})
	}
}

// --- Synchronizable + OneShot -----------------------------------------------

// NetworkSnapshot reports only the spray's own data; its position is local to
// the enemy it hangs under (~zero), and the host link travels as the snapshot's
// ParentID, so the client re-parents it onto the same enemy and it follows the
// sliding body for free. The interface is implemented, but OneShot means the
// server only ever sends this once -- at birth.
func (b *BloodBurst) NetworkSnapshot() engine.Snapshot {
	return engine.Snapshot{
		Kind: core.KindBlood,
		Pos:  b.Transform().Position,
		Extra: map[string]float64{
			"dx":        b.dir.X,
			"dy":        b.dir.Y,
			"intensity": b.intensity,
		},
	}
}

func (b *BloodBurst) ApplyNetworkSnapshot(s engine.Snapshot) {
	b.Transform().Position = s.Pos
	b.dir = engine.Vector2{X: s.Extra["dx"], Y: s.Extra["dy"]}
	b.intensity = math.Max(s.Extra["intensity"], 1)
}

func (b *BloodBurst) Authority() engine.Authority { return engine.AuthorityServer }

func (b *BloodBurst) OneShot() {}

var bloodImg *ebiten.Image //nolint:gochecknoglobals

func bloodImage() *ebiten.Image {
	if bloodImg == nil {
		bloodImg = core.SolidImage(bloodSize, bloodColor)
	}

	return bloodImg
}
