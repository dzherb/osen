package level

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/player"
)

// stubHost is a minimal RealityHost fake so a test can hand the director
// several players without going through a real single-player/co-op host --
// BuildScene/OnSwitch are unused by the commands under test here.
type stubHost struct{ players []*player.Player }

func (h stubHost) Players() []*player.Player { return h.players }

func (stubHost) BuildScene(core.Reality, int64, []*player.Player) (*engine.Scene, *ForestGate) {
	return nil, nil
}

func (stubHost) OnSwitch(core.Reality, int64) {}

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

	ctx := CommandContext{
		Mode:  ModeSinglePlayer,
		Reply: func(line string) { replies = append(replies, line) },
	}

	// Disabled: any command yields the notice and never runs.
	s.Dispatch("/echo a b", false, ctx)
	assert.False(t, ran)
	assert.Equal(t, []string{i18n.T("cmd.disabled")}, replies)

	// Enabled + known: runs with the parsed args, no reply.
	replies = nil

	s.Dispatch("/echo a b", true, ctx)
	assert.True(t, ran)
	assert.Equal(t, []string{"a", "b"}, gotArgs)
	assert.Empty(t, replies)

	// Unknown command: private notice.
	replies = nil

	s.Dispatch("/nope", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.unknown", "nope")}, replies)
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

	reply := func(line string) { replies = append(replies, line) }
	sp := CommandContext{Mode: ModeSinglePlayer, Reply: reply}
	coop := CommandContext{Mode: ModeCoop, Reply: reply}

	// A co-op command in single-player is rejected with a generic notice, not run.
	s.Dispatch("/coop", true, sp)
	assert.Equal(t, 0, ran)
	assert.Equal(t, []string{i18n.Tf("cmd.only_coop", "coop")}, replies)

	// A single-player command on the server is rejected the same way.
	replies = nil

	s.Dispatch("/sponly", true, coop)
	assert.Equal(t, 0, ran)
	assert.Equal(t, []string{i18n.Tf("cmd.only_single_player", "sponly")}, replies)

	// In its own mode each runs.
	replies = nil

	s.Dispatch("/coop", true, coop)
	s.Dispatch("/sponly", true, sp)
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
	s.Dispatch("/kick bob", true, CommandContext{Mode: ModeSinglePlayer, Reply: reply})
	assert.Equal(t, []string{i18n.Tf("cmd.only_coop", "kick")}, replies)

	// Co-op, no target: usage notice, Kick never called.
	replies = nil

	s.Dispatch("/kick", true, CommandContext{
		Mode:  ModeCoop,
		Reply: reply,
		Kick:  func(target string) { kicked = target },
	})
	assert.Equal(t, []string{i18n.T("cmd.kick.usage")}, replies)
	assert.Empty(t, kicked)

	// Co-op with a target: the whole name (spaces included) reaches the server.
	replies = nil

	s.Dispatch("/kick Bob The Builder", true, CommandContext{
		Mode:  ModeCoop,
		Reply: reply,
		Kick:  func(target string) { kicked = target },
	})
	assert.Equal(t, "Bob The Builder", kicked)
	assert.Empty(t, replies)
}

func TestHelpCommand(t *testing.T) {
	t.Parallel()

	s := DefaultCommands()

	var replies []string

	reply := func(line string) { replies = append(replies, line) }

	// No arg in single-player: header + one line per allowed command. /kick is
	// ScopeCoop, so it's omitted; /help and /rerun (ScopeAny) are listed.
	s.Dispatch("/help", true, CommandContext{Mode: ModeSinglePlayer, Reply: reply})
	require.Equal(t, i18n.T("cmd.help.header"), replies[0])
	assert.Contains(t, replies, i18n.T(s.byName["rerun"].Help))
	assert.NotContains(
		t,
		replies,
		i18n.T(s.byName["kick"].Help),
		"co-op command hidden in single-player",
	)

	// Named command: just its one-line Help.
	replies = nil

	s.Dispatch("/help rerun", true, CommandContext{Mode: ModeSinglePlayer, Reply: reply})
	assert.Equal(t, []string{i18n.T(s.byName["rerun"].Help)}, replies)

	// Out-of-mode command by name: unknown notice, not its Help.
	replies = nil

	s.Dispatch("/help kick", true, CommandContext{Mode: ModeSinglePlayer, Reply: reply})
	assert.Equal(t, []string{i18n.Tf("cmd.unknown", "kick")}, replies)
}

func TestHelpNoDescription(t *testing.T) {
	t.Parallel()

	s := DefaultCommands()
	s.Register(Command{Name: "bare"}) // no Help key

	var replies []string

	reply := func(line string) { replies = append(replies, line) }
	ctx := CommandContext{Mode: ModeSinglePlayer, Reply: reply}

	// Listed by name so it's still discoverable, not silently dropped.
	s.Dispatch("/help", true, ctx)
	assert.Contains(t, replies, "/bare")

	// Named lookup on it: a "no description" notice, not a blank line.
	replies = nil

	s.Dispatch("/help bare", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.help.no_description", "bare")}, replies)
}

func TestCommandComplete(t *testing.T) {
	t.Parallel()

	s := NewCommandSet()
	s.Register(
		Command{
			Name:  "kick",
			Scope: ScopeCoop,
			Suggest: func(ctx CompletionContext, _ []string, i int) []string {
				if i != 0 {
					return nil
				}

				return ctx.Players()
			},
		},
	)
	s.Register(Command{Name: "kill", Scope: ScopeCoop})
	s.Register(Command{Name: "rerun", Scope: ScopeAny})

	ctx := CompletionContext{
		Mode:    ModeCoop,
		Players: func() []string { return []string{"carol", "bob", "alice"} },
	}
	comp := func(text string) string { return s.Complete(text, ctx) }

	// Command-name completion: alphabetically-first prefix match.
	assert.Equal(t, "erun", comp("/r"))
	assert.Equal(t, "ck", comp("/ki")) // "kick" before "kill"
	assert.Equal(t, "l", comp("/kil"))
	assert.Empty(t, comp("/kick"), "exact name, no space -> no ghost yet")
	assert.Empty(t, comp("/"), "bare slash -> wait for a character")
	assert.Empty(t, comp("hello"), "not a command")

	// Argument completion: alphabetically-first roster name with the prefix.
	assert.Equal(t, "lice", comp("/kick a")) // alice before others
	assert.Equal(t, "ob", comp("/kick b"))
	assert.Equal(t, "alice", comp("/kick "), "empty arg -> first name whole")
	assert.Empty(t, comp("/kick zzz"), "no matching name")
	assert.Empty(t, comp("/rerun x"), "command has no Suggest -> no arg ghost")

	// Out-of-mode commands are never suggested (kick/kill are co-op only).
	sp := ctx
	sp.Mode = ModeSinglePlayer

	assert.Empty(t, s.Complete("/ki", sp), "co-op command hidden in single-player")
	assert.Equal(t, "erun", s.Complete("/r", sp), "any-scope command still suggested")
	assert.Empty(t, s.Complete("/kick b", sp), "co-op command's args hidden too")
}

func TestKickSuggestExcludesSelf(t *testing.T) {
	t.Parallel()

	s := DefaultCommands()
	ctx := CompletionContext{
		Mode:    ModeCoop,
		Self:    "bob",
		Players: func() []string { return []string{"alice", "bob", "carol"} },
	}

	// "bob" is the caller: never offered, even when it's the only prefix match.
	assert.Empty(t, s.Complete("/kick b", ctx), "no self-kick suggestion")
	assert.Equal(t, "lice", s.Complete("/kick a", ctx))
	assert.Equal(t, "alice", s.Complete("/kick ", ctx), "self dropped from the roster")
}

func TestReviveKillCommands(t *testing.T) {
	t.Parallel()

	_, p, d := newDirector(t)
	p.SetUsername("bob")

	var replies []string

	reply := func(line string) { replies = append(replies, line) }
	ctx := CommandContext{Mode: ModeSinglePlayer, Director: d, Caller: "bob", Reply: reply}

	s := DefaultCommands()

	// No-arg /kill defaults to the caller.
	s.Dispatch("/kill", true, ctx)
	assert.True(t, p.IsDead())
	assert.Equal(t, []string{i18n.Tf("cmd.kill.done", "bob")}, replies)

	// No-arg /revive defaults to the caller too.
	replies = nil

	s.Dispatch("/revive", true, ctx)
	assert.False(t, p.IsDead())
	assert.Equal(t, []string{i18n.Tf("cmd.revive.done", "bob")}, replies)

	// A named target that isn't in the roster gets a private not-found notice.
	replies = nil

	s.Dispatch("/kill nobody", true, ctx)
	assert.False(t, p.IsDead(), "unknown target left alone")
	assert.Equal(t, []string{i18n.Tf("cmd.player_not_found", "nobody")}, replies)
}

func TestStatsCommand(t *testing.T) {
	t.Parallel()

	_, p, d := newDirector(t)
	p.SetUsername("bob")

	var replies []string

	reply := func(line string) { replies = append(replies, line) }
	ctx := CommandContext{Mode: ModeSinglePlayer, Director: d, Caller: "bob", Reply: reply}

	s := DefaultCommands()

	// No-arg (and "show") list every stat, one line each.
	s.Dispatch("/stats", true, ctx)
	assert.Len(t, replies, len(statFields))
	assert.Contains(
		t,
		replies,
		"speed: "+strconv.FormatFloat(player.DefaultStats.Speed, 'g', -1, 64),
	)

	// set assigns; bump adds to the current value.
	replies = nil

	s.Dispatch("/stats set speed 200", true, ctx)
	assert.Equal(t, 200.0, p.Stats.Speed)
	assert.Equal(t, []string{i18n.Tf("cmd.stats.done", "bob", "speed", "200")}, replies)

	replies = nil

	s.Dispatch("/stats bump speed 50", true, ctx)
	assert.Equal(t, 250.0, p.Stats.Speed)

	// maxhp mirrors into Health.Max and clamps HP down if it shrank.
	replies = nil

	s.Dispatch("/stats set maxhp 5", true, ctx)
	assert.Equal(t, 5, p.Max)
	assert.Equal(t, 5, p.HP)

	// An unknown stat gets a private notice, no mutation.
	replies = nil

	s.Dispatch("/stats set nope 1", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.stats.unknown_stat", "nope")}, replies)

	// set_default with no stat resets everything, including a full heal.
	replies = nil

	s.Dispatch("/stats set_default", true, ctx)
	assert.Equal(t, player.DefaultStats, p.Stats)
	assert.Equal(t, player.DefaultStats.MaxHP, p.Max)
	assert.Equal(t, player.DefaultStats.MaxHP, p.HP)
	assert.Equal(t, []string{i18n.Tf("cmd.stats.reset_all", "bob")}, replies)

	// set_default with one stat resets just that field.
	replies = nil

	s.Dispatch("/stats set speed 999", true, ctx)
	s.Dispatch("/stats set_default speed", true, ctx)
	assert.Equal(t, player.DefaultStats.Speed, p.Stats.Speed)
}

func TestStatsCommandUsage(t *testing.T) {
	t.Parallel()

	_, _, d := newDirector(t)

	var replies []string

	reply := func(line string) { replies = append(replies, line) }
	ctx := CommandContext{Mode: ModeSinglePlayer, Director: d, Caller: "bob", Reply: reply}

	s := DefaultCommands()

	// Too few args to "set" -> just that form's usage line, not all four.
	s.Dispatch("/stats set speed", true, ctx)
	assert.Equal(t, []string{i18n.T("cmd.stats.usage.set")}, replies)

	// A non-numeric value -> the same single usage line.
	replies = nil

	s.Dispatch("/stats bump speed fast", true, ctx)
	assert.Equal(t, []string{i18n.T("cmd.stats.usage.bump")}, replies)

	// An unrecognized action -> every form, since the intended one is unknown.
	replies = nil

	s.Dispatch("/stats nonsense", true, ctx)
	assert.Equal(t, []string{
		i18n.T("cmd.stats.usage.show"),
		i18n.T("cmd.stats.usage.set"),
		i18n.T("cmd.stats.usage.bump"),
		i18n.T("cmd.stats.usage.set_default"),
	}, replies)

	// show's [player] is one token; a stray extra word is a usage error, not a
	// (doomed) attempt to look up "bob smith" as a joined multi-word name.
	replies = nil

	s.Dispatch("/stats show bob smith", true, ctx)
	assert.Equal(t, []string{i18n.T("cmd.stats.usage.show")}, replies)
}

func TestStatsSuggest(t *testing.T) {
	t.Parallel()

	ctx := CompletionContext{Players: func() []string { return []string{"alice", "bob"} }}

	assert.Equal(t, []string{"set", "bump", "show", "set_default"}, statsSuggest(ctx, nil, 0))

	// show's argument is a player, not a stat -- the bug being fixed here.
	assert.Equal(t, []string{"alice", "bob"}, statsSuggest(ctx, []string{"show"}, 1))

	// set/bump: stat at 1, no hint for the value at 2, player at 3.
	assert.Contains(t, statsSuggest(ctx, []string{"set"}, 1), "speed")
	assert.Nil(t, statsSuggest(ctx, []string{"set", "speed"}, 2))
	assert.Equal(t, []string{"alice", "bob"}, statsSuggest(ctx, []string{"set", "speed", "200"}, 3))
	assert.Contains(t, statsSuggest(ctx, []string{"bump"}, 1), "speed")

	// set_default: stat at 1, its optional player at 2.
	assert.Contains(t, statsSuggest(ctx, []string{"set_default"}, 1), "speed")
	assert.Equal(
		t,
		[]string{"alice", "bob"},
		statsSuggest(ctx, []string{"set_default", "speed"}, 2),
	)
}

func TestStatsCommandTargetsAnotherPlayer(t *testing.T) {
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

	// A trailing player name after the required args retargets set/bump/show.
	s.Dispatch("/stats set speed 999 bob", true, ctx)
	assert.Equal(t, 999.0, bob.Stats.Speed)
	assert.Equal(t, player.DefaultStats.Speed, alice.Stats.Speed, "caller untouched")
	assert.Equal(t, []string{i18n.Tf("cmd.stats.done", "bob", "speed", "999")}, replies)

	replies = nil

	s.Dispatch("/stats show bob", true, ctx)
	assert.Contains(t, replies, "speed: 999")

	// set_default's lone token resolves as a stat name first (the common
	// case), not a player name -- it always applies to the caller here.
	replies = nil

	s.Dispatch("/stats set_default speed bob", true, ctx)
	assert.Equal(t, player.DefaultStats.Speed, bob.Stats.Speed)
	defSpeed := strconv.FormatFloat(player.DefaultStats.Speed, 'g', -1, 64)
	assert.Equal(t, []string{i18n.Tf("cmd.stats.done", "bob", "speed", defSpeed)}, replies)

	// An unrecognized token falls back to a bare player name: reset all.
	bob.Stats.Speed = 999

	replies = nil

	s.Dispatch("/stats set_default bob", true, ctx)
	assert.Equal(t, player.DefaultStats, bob.Stats)
	assert.Equal(t, []string{i18n.Tf("cmd.stats.reset_all", "bob")}, replies)

	// An unknown target gets the shared not-found notice.
	replies = nil

	s.Dispatch("/stats show nobody", true, ctx)
	assert.Equal(t, []string{i18n.Tf("cmd.player_not_found", "nobody")}, replies)
}

func TestSpawnPickupsNearCaller(t *testing.T) {
	t.Parallel()

	eng := engine.NewEngine(ViewW, ViewH)
	eng.Scenes.Goto(engine.NewScene())

	alice := player.New()
	alice.SetUsername("alice")
	alice.Transform().Position = engine.Vector2{X: 100, Y: 100}

	bob := player.New()
	bob.SetUsername("bob")
	bob.Transform().Position = engine.Vector2{X: 2000, Y: 2000}

	d := NewRealityDirector(
		eng,
		stubHost{players: []*player.Player{alice, bob}},
		NewLocalLog(NewGameLog()),
	)

	s := DefaultCommands()

	var reply string

	ctx := CommandContext{
		Mode: ModeCoop, Director: d, Caller: "bob",
		Reply: func(l string) { reply = l },
	}

	s.Dispatch("/coins 1", true, ctx)
	eng.Simulate(1.0 / 60.0) // flush the QueueAddChild that lands the spawned coin

	require.Equal(t, "spawned 1 coins", reply)

	kids := eng.Scenes.Current().Children()
	require.Len(t, kids, 1, "exactly the one spawned coin")

	pos := kids[0].Transform().Position
	assert.InDelta(
		t,
		bob.Transform().Position.X,
		pos.X,
		spawnJitter,
		"clustered near the caller, not players[0]",
	)
	assert.InDelta(
		t,
		bob.Transform().Position.Y,
		pos.Y,
		spawnJitter,
		"clustered near the caller, not players[0]",
	)
}

func TestRerunRestartsForestSameSeed(t *testing.T) {
	t.Parallel()

	_, p, d := newDirector(t)
	d.EnterCity()

	assert.False(t, d.Rerun("", 0), "rerun in the city is a no-op")

	d.switchTo(core.Forest)
	seed := d.Seed()

	p.HP = 0 // mid-run death
	require.True(t, p.IsDead())

	assert.True(t, d.Rerun("", 0), "rerun in the forest runs")
	assert.Equal(t, core.Forest, d.Reality(), "still in the forest")
	assert.Equal(t, seed, d.Seed(), "same seed -> same layout")
	assert.False(t, p.IsDead(), "party revived for the fresh run")
	assert.Equal(t, SpawnPos(), p.Transform().Position, "back at the start room spawn")
}

func TestRerunCommandWithSeed(t *testing.T) {
	t.Parallel()

	_, _, d := newDirector(t)
	s := DefaultCommands()

	var replies []string

	reply := func(text string) { replies = append(replies, text) }

	d.EnterCity()
	d.switchTo(core.Forest)
	original := d.SeedString()

	// Bad seed: usage notice, no rerun.
	s.Dispatch(
		"/rerun nope",
		true,
		CommandContext{Mode: ModeSinglePlayer, Director: d, Reply: reply},
	)
	assert.Equal(t, []string{i18n.T("cmd.rerun.bad_seed")}, replies)
	assert.Equal(t, original, d.SeedString(), "unchanged after a rejected seed")

	// Valid seed, possibly split across args ("AB23" "CD45"): rerun adopts it.
	replies = nil

	s.Dispatch(
		"/rerun AB23 CD45",
		true,
		CommandContext{Mode: ModeSinglePlayer, Director: d, Reply: reply},
	)
	assert.Empty(t, replies, "success logs to the shared log, no private reply")
	assert.Equal(t, "AB23 CD45", d.SeedString())
}

func TestSeedCommand(t *testing.T) {
	t.Parallel()

	_, _, d := newDirector(t)
	s := DefaultCommands()

	var replies []string

	reply := func(text string) { replies = append(replies, text) }

	d.EnterCity()
	s.Dispatch("/seed", true, CommandContext{Mode: ModeSinglePlayer, Director: d, Reply: reply})
	assert.Equal(
		t,
		[]string{i18n.T("cmd.seed.forest_only")},
		replies,
		"/seed only works in the forest",
	)

	replies = nil

	d.switchTo(core.Forest)
	s.Dispatch("/seed", true, CommandContext{Mode: ModeSinglePlayer, Director: d, Reply: reply})
	assert.Equal(
		t,
		[]string{d.SeedString()},
		replies,
		"/seed reports the live forest's seed string",
	)
}
