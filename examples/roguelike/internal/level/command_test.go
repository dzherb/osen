package level

import (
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
			Suggest: func(ctx CompletionContext, i int) []string {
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
