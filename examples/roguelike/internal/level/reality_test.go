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
	gameLog := NewGameLog()
	host := NewSinglePlayerHost(eng.Camera, gameLog, p)
	d := NewRealityDirector(eng, host, NewLocalLog(gameLog))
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
	gate := engine.Vector2{X: RoomW / 2, Y: RoomH/2 - 220*core.Scale}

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
		p.Transform().Position = SpawnPos()

		eng.Simulate(1.0 / 60)
	}

	assert.Equal(t, core.City, d.reality, "no one on the gate -> stay in the city")
}

func TestRealityWipeReturnsToCity(t *testing.T) {
	t.Parallel()

	eng, p, d := newDirector(t)
	d.EnterCity()
	d.switchTo(core.Forest)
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

func TestBuildAuthoritativeReality(t *testing.T) {
	t.Parallel()

	players := []*player.Player{player.New(), player.New()}

	city, gate := BuildAuthoritativeReality(core.City, 0, players)
	assert.NotNil(t, gate, "the city has a forest gate")
	assert.Len(
		t,
		core.Collect(city, func(*player.Player) bool { return true }),
		2,
		"both players placed",
	)

	forest, gate := BuildAuthoritativeReality(core.Forest, 123, players[:1])
	assert.Nil(t, gate, "the forest has no gate")
	assert.Equal(t, SpawnPos(), players[0].Transform().Position, "placed at the spawn")
	assert.Len(t, core.Collect(forest, func(*player.Player) bool { return true }), 1)
}

func TestNewSeed(t *testing.T) {
	t.Parallel()

	str, n := newSeed()
	assert.Regexp(t, `^[23456789A-HJ-NP-Z]{4} [23456789A-HJ-NP-Z]{4}$`, str, "Isaac-style 4+4 code")
	assert.NotZero(t, n, "hashed into a usable RNG seed")
}

func TestParseSeed(t *testing.T) {
	t.Parallel()

	str, n, ok := parseSeed("ab23 cd45")
	assert.True(t, ok)
	assert.Equal(t, "AB23 CD45", str, "canonicalized: uppercase, space-separated")
	assert.NotZero(t, n)

	// A generated seed's own display form round-trips back to the same RNG value.
	genStr, genN := newSeed()
	str, n, ok = parseSeed(genStr)
	assert.True(t, ok)
	assert.Equal(t, genStr, str)
	assert.Equal(t, genN, n)

	_, _, ok = parseSeed("short")
	assert.False(t, ok, "wrong length")

	_, _, ok = parseSeed("ab23cd4!")
	assert.False(t, ok, "character outside the seed alphabet")

	_, _, ok = parseSeed("ab23cd41")
	assert.False(t, ok, "1 is excluded from the seed alphabet")
}
