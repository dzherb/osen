package level

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// TestMain runs the package headless, so scene builders skip ebiten sprites.
func TestMain(m *testing.M) {
	core.Headless = true

	os.Exit(m.Run())
}

// newDirector wires an engine with the director in Persistent (high z so it
// updates after the scene), as buildSP does.
func newDirector(t *testing.T) (*engine.Engine, *player.Player, *RealityDirector) {
	t.Helper()

	eng := engine.NewEngine(ViewW, ViewH)
	eng.Physics = &engine.PhysicsWorld{}
	eng.Camera = engine.NewCamera(ViewW, ViewH)
	eng.Scenes.Persistent.SetZIndex(1000)

	p := player.New()
	d := NewRealityDirector(eng, NewGameLog(), p)
	eng.Scenes.Persistent.AddChild(d)

	return eng, p, d
}

func TestRealityGateToForest(t *testing.T) {
	t.Parallel()

	eng, p, d := newDirector(t)

	d.EnterCity()
	require.Equal(t, core.City, d.reality)

	// One alive player standing on the gate satisfies "everyone on it". Hold it
	// there each frame and let collision + the director catch up.
	gate := engine.Vector2{X: RoomW / 2, Y: RoomH/2 - 220}

	for range 8 {
		p.Transform().Position = gate

		eng.Simulate(1.0 / 60)

		if d.reality == core.Forest {
			break
		}
	}

	assert.Equal(t, core.Forest, d.reality, "all players on the gate -> forest")
}

func TestRealityGateNeedsEveryone(t *testing.T) {
	t.Parallel()

	eng, p, d := newDirector(t)
	d.EnterCity()

	// Player nowhere near the gate: nothing should happen.
	for range 8 {
		p.Transform().Position = citySpawn(p.Room().(*Room))

		eng.Simulate(1.0 / 60)
	}

	assert.Equal(t, core.City, d.reality, "no one on the gate -> stay in the city")
}

func TestRealityWipeReturnsToCity(t *testing.T) {
	t.Parallel()

	eng, p, d := newDirector(t)
	d.EnterCity()
	d.enterForest()
	require.Equal(t, core.Forest, d.reality)

	p.HP = 0 // wipe
	require.True(t, p.IsDead())

	for range 4 {
		eng.Simulate(1.0 / 60)

		if d.reality == core.City {
			break
		}
	}

	assert.Equal(t, core.City, d.reality, "party wipe -> back to the city")
	assert.False(t, p.IsDead(), "revived on arrival in the city")
}
