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
	s.Dispatch("/echo a b", false, ctx)
	assert.False(t, ran)
	assert.Equal(t, []string{"commands are disabled in this world"}, replies)

	// Enabled + known: runs with the parsed args, no reply.
	replies = nil

	s.Dispatch("/echo a b", true, ctx)
	assert.True(t, ran)
	assert.Equal(t, []string{"a", "b"}, gotArgs)
	assert.Empty(t, replies)

	// Unknown command: private notice.
	replies = nil

	s.Dispatch("/nope", true, ctx)
	assert.Equal(t, []string{"unknown command: nope"}, replies)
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
