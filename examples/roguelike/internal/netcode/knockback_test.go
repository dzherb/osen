package netcode

import (
	"fmt"
	"testing"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/enemy"
	"osen/examples/roguelike/internal/level"
	"osen/examples/roguelike/internal/player"
)

// Regression for knockback tunneling: replicate the real co-op server tick
// (real engine wiring, real reality scenes, real netInput-fed players, dt=1/30)
// -- the victim is pressed at a wall while the attacker chases and swings
// point-blank. One 30Hz tick of knockback used to move the body further than
// its own height; intersection-based aabbMTV then flipped the push to the
// perpendicular axis and the body swam through the wall into the void.
//
// The matrix covers both realities (forest rooms sit at non-origin offsets),
// every wall plus a corner, and the victim idle / pressing into the wall /
// strafing along it. Nobody -- victim or forest enemy -- may end up in the void
// between rooms.
func TestServerKnockbackNoEscape(t *testing.T) { //nolint:paralleltest // global Headless
	core.Headless = true

	walls := map[string]engine.Vector2{
		"west":      {X: -1},
		"east":      {X: 1},
		"north":     {Y: -1},
		"south":     {Y: 1},
		"nw-corner": {X: -1, Y: -1},
	}
	victimInputs := map[string]func(dir engine.Vector2) engine.Vector2{
		"idle":      func(engine.Vector2) engine.Vector2 { return engine.Vector2{} },
		"into-wall": func(dir engine.Vector2) engine.Vector2 { return dir },
		"strafe":    func(dir engine.Vector2) engine.Vector2 { return engine.Vector2{X: -dir.Y, Y: dir.X} },
	}

	for _, reality := range []core.Reality{core.City, core.Forest} { //nolint:paralleltest // global Headless
		for wallName, dir := range walls {
			for inputName, vInput := range victimInputs {
				name := fmt.Sprintf("%v/%s/%s", reality, wallName, inputName)
				t.Run(name, func(t *testing.T) {
					runKnockbackScenario(t, reality, dir, vInput(dir))
				})
			}
		}
	}
}

func runKnockbackScenario(t *testing.T, r core.Reality, dir, victimInput engine.Vector2) {
	t.Helper()

	// Mirror RunServer's engine setup.
	eng := engine.NewEngine(level.ViewW, level.ViewH)
	eng.Physics = &engine.PhysicsWorld{}

	victim, vin := newServerPlayer(spawnPos())
	attacker, ain := newServerPlayer(spawnPos())

	scene, _ := level.BuildAuthoritativeReality(r, 123, []*player.Player{victim, attacker})
	eng.Scenes.Goto(scene)

	const dt = 1.0 / tickRate

	// Phase 1: both walk toward the wall until pinned (a room is at most 1024px
	// across; 400 ticks at 170px/s crosses it several times over).
	for range 400 {
		vin.set(Msg{T: msgInput, DX: dir.X, DY: dir.Y})
		ain.set(Msg{T: msgInput, DX: dir.X, DY: dir.Y})
		eng.Simulate(dt)
	}

	attacker.Transform().Position = victim.Transform().Position // point-blank

	// Phase 2: attacker chases into the wall and mashes attack; the victim acts
	// per scenario. Nobody may end up in the void.
	for i := range 300 {
		vin.set(Msg{T: msgInput, DX: victimInput.X, DY: victimInput.Y})
		ain.set(Msg{T: msgInput, DX: dir.X, DY: dir.Y, Attack: true})
		eng.Simulate(dt)

		if pos := victim.Transform().Position; level.InVoid(pos) {
			t.Fatalf("tick %d: victim escaped into the void: %v", i, pos)
		}

		for _, e := range core.Collect(scene, func(*enemy.Enemy) bool { return true }) {
			if pos := e.Transform().Position; level.InVoid(pos) {
				t.Fatalf("tick %d: enemy %d escaped into the void: %v", i, e.ID(), pos)
			}
		}
	}
}
