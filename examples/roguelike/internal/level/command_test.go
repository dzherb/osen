package level

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/examples/roguelike/internal/core"
)

func TestIsCommand(t *testing.T) {
	t.Parallel()

	assert.True(t, IsCommand("/rerun"))
	assert.True(t, IsCommand("  /rerun arg"))
	assert.False(t, IsCommand("hello"))
	assert.False(t, IsCommand(""))
}

func TestCommandDispatch(t *testing.T) {
	t.Parallel()

	s := NewCommandSet()

	var (
		gotArgs []string
		ran     bool
	)

	s.Register(Command{Name: "echo", Run: func(_ CommandContext, args []string) {
		ran, gotArgs = true, args
	}})

	var replies []string

	ctx := CommandContext{Reply: func(line string) { replies = append(replies, line) }}

	// Disabled: any command yields the notice and never runs.
	s.Dispatch("/echo a b", false, ModeSinglePlayer, ctx)
	assert.False(t, ran)
	assert.Equal(t, []string{"commands are disabled in this world"}, replies)

	// Enabled + known: runs with the parsed args, no reply.
	replies = nil

	s.Dispatch("/echo a b", true, ModeSinglePlayer, ctx)
	assert.True(t, ran)
	assert.Equal(t, []string{"a", "b"}, gotArgs)
	assert.Empty(t, replies)

	// Unknown command: private notice.
	replies = nil

	s.Dispatch("/nope", true, ModeSinglePlayer, ctx)
	assert.Equal(t, []string{"unknown command: nope"}, replies)
}

func TestCommandScope(t *testing.T) {
	t.Parallel()

	s := NewCommandSet()

	var ran int

	s.Register(
		Command{
			Name:  "sponly",
			Scope: ScopeSinglePlayer,
			Run:   func(CommandContext, []string) { ran++ },
		},
	)
	s.Register(
		Command{Name: "coop", Scope: ScopeCoop, Run: func(CommandContext, []string) { ran++ }},
	)

	var replies []string

	ctx := CommandContext{Reply: func(line string) { replies = append(replies, line) }}

	// A co-op command in single-player is rejected with a generic notice, not run.
	s.Dispatch("/coop", true, ModeSinglePlayer, ctx)
	assert.Equal(t, 0, ran)
	assert.Equal(t, []string{"/coop only works in co-op"}, replies)

	// A single-player command on the server is rejected the same way.
	replies = nil

	s.Dispatch("/sponly", true, ModeCoop, ctx)
	assert.Equal(t, 0, ran)
	assert.Equal(t, []string{"/sponly only works in single-player"}, replies)

	// In its own mode each runs.
	replies = nil

	s.Dispatch("/coop", true, ModeCoop, ctx)
	s.Dispatch("/sponly", true, ModeSinglePlayer, ctx)
	assert.Equal(t, 2, ran)
	assert.Empty(t, replies)
}

func TestKickCommand(t *testing.T) {
	t.Parallel()

	s := DefaultCommands()

	var (
		kicked  string
		replies []string
	)

	reply := func(line string) { replies = append(replies, line) }

	// Single-player: /kick is ScopeCoop, so it's rejected before Run.
	s.Dispatch("/kick bob", true, ModeSinglePlayer, CommandContext{Reply: reply})
	assert.Equal(t, []string{"/kick only works in co-op"}, replies)

	// Co-op, no target: usage notice, Kick never called.
	replies = nil

	s.Dispatch("/kick", true, ModeCoop, CommandContext{
		Reply: reply,
		Kick:  func(target string) { kicked = target },
	})
	assert.Equal(t, []string{"usage: /kick <name>"}, replies)
	assert.Empty(t, kicked)

	// Co-op with a target: the whole name (spaces included) reaches the server.
	replies = nil

	s.Dispatch("/kick Bob The Builder", true, ModeCoop, CommandContext{
		Reply: reply,
		Kick:  func(target string) { kicked = target },
	})
	assert.Equal(t, "Bob The Builder", kicked)
	assert.Empty(t, replies)
}

func TestRerunRestartsForestSameSeed(t *testing.T) {
	t.Parallel()

	_, p, d := newDirector(t)
	d.EnterCity()

	assert.False(t, d.Rerun(), "rerun in the city is a no-op")

	d.switchTo(core.Forest)
	seed := d.Seed()

	p.HP = 0 // mid-run death
	require.True(t, p.IsDead())

	assert.True(t, d.Rerun(), "rerun in the forest runs")
	assert.Equal(t, core.Forest, d.Reality(), "still in the forest")
	assert.Equal(t, seed, d.Seed(), "same seed -> same layout")
	assert.False(t, p.IsDead(), "party revived for the fresh run")
	assert.Equal(t, SpawnPos(), p.Transform().Position, "back at the start room spawn")
}
