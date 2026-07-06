package level

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/player"
)

func TestBuffCommand(t *testing.T) {
	t.Parallel()

	_, p, d := newDirector(t)
	p.SetUsername("bob")

	var replies []string

	reply := func(line string) { replies = append(replies, line) }
	ctx := CommandContext{Mode: ModeSinglePlayer, Director: d, Caller: "bob", Reply: reply}

	s := DefaultCommands()

	// No active buffs: show (and the no-arg default) says so.
	s.Dispatch("/buff", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.buff.none", "bob")}, replies)

	// set applies the named debug buff and scales the stat while it's active.
	replies = nil
	baseSpeed := p.Stats.Speed

	s.Dispatch("/buff set speed", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.buff.applied", "bob", "speed")}, replies)
	assert.True(t, p.Has(core.BuffSpeed))
	assert.Equal(t, baseSpeed*buffTestSpeedMult, p.Stats.Speed)

	// show now lists it.
	replies = nil

	s.Dispatch("/buff show", true, ctx)
	assert.Len(t, replies, 1)
	assert.Contains(t, replies[0], "speed")

	// An unknown type gets a private notice, no mutation.
	replies = nil

	s.Dispatch("/buff set nope", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.buff.unknown_type", "nope")}, replies)

	// clear <type> removes just that one and restores the stat mod.
	replies = nil

	s.Dispatch("/buff clear speed", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.buff.cleared", "bob", "speed")}, replies)
	assert.False(t, p.Has(core.BuffSpeed))
	assert.Equal(t, baseSpeed, p.Stats.Speed)

	// clear with no type drops everything.
	s.Dispatch("/buff set burning", true, ctx)
	s.Dispatch("/buff set regen", true, ctx)

	replies = nil

	s.Dispatch("/buff clear", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.buff.cleared_all", "bob")}, replies)
	assert.Empty(t, p.Active())
}

func TestBuffCommandTargetsAnotherPlayer(t *testing.T) {
	t.Parallel()

	alice := player.New()
	alice.SetUsername("alice")

	bob := player.New()
	bob.SetUsername("bob")

	eng := engine.NewEngine(ViewW, ViewH)
	d := NewRealityDirector(
		eng,
		stubHost{players: []*player.Player{alice, bob}},
		NewLocalLog(NewGameLog()),
	)

	var replies []string

	reply := func(line string) { replies = append(replies, line) }
	ctx := CommandContext{Mode: ModeSinglePlayer, Director: d, Caller: "alice", Reply: reply}

	s := DefaultCommands()

	s.Dispatch("/buff set regen bob", true, ctx)
	assert.True(t, bob.Has(core.BuffRegen))
	assert.False(t, alice.Has(core.BuffRegen))

	replies = nil

	s.Dispatch("/buff show bob", true, ctx)
	assert.Len(t, replies, 1)
	assert.Contains(t, replies[0], "regen")

	// An unknown target gets the shared not-found notice.
	replies = nil

	s.Dispatch("/buff show nobody", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.player_not_found", "nobody")}, replies)
}
