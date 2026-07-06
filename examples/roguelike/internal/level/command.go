package level

import (
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/pickup"
	"osen/examples/roguelike/internal/player"
)

// /rocks and /coins tuning: debug/test commands, not real gameplay features --
// they spawn a cluster of one pickup kind so its behaviour (push-apart for
// rocks, magnet/collect for coins) can be eyeballed live.
const (
	defaultSpawnCount = 15
	maxSpawnCount     = 60
	// spawn radius: small, so they start piled up and visibly spread out.
	spawnJitter = 40 * core.Scale

	// debugPickupLifetime bounds how long a debug-spawned pickup lives. Without
	// it, repeated /rocks or /coins runs pile up uncollected items forever (Rock
	// never collects at all); every synced entity rides in one UDP datagram per
	// server tick, and enough of them eventually overflow it, silently dropping
	// that tick for every client -- which looks like "commands stop spawning
	// things" and "existing items stop moving" at once.
	debugPickupLifetime = 30 // seconds
)

// GameMode is where a command line is being dispatched: single-player or the
// co-op server. Dispatch matches it against a command's Scope so a command
// never has to check the mode itself.
type GameMode uint8

const (
	ModeSinglePlayer GameMode = iota
	ModeCoop
)

// CommandScope declares where a command is allowed to run. The zero value
// (ScopeAny) runs everywhere; ScopeSinglePlayer/ScopeCoop restrict it, and
// Dispatch rejects a mismatch with a generic "only works in <mode>" notice.
type CommandScope uint8

const (
	ScopeAny CommandScope = iota
	ScopeSinglePlayer
	ScopeCoop
)

// allows reports whether a command with this scope may run in mode.
func (s CommandScope) allows(mode GameMode) bool {
	switch s {
	case ScopeAny:
		return true
	case ScopeSinglePlayer:
		return mode == ModeSinglePlayer
	case ScopeCoop:
		return mode == ModeCoop
	default:
		return true
	}
}

// requires returns the mode this scope demands, for the rejection notice. Only
// meaningful for the restricted scopes (ScopeAny never rejects).
func (s CommandScope) requires() GameMode {
	if s == ScopeSinglePlayer {
		return ModeSinglePlayer
	}

	return ModeCoop
}

// CommandContext is what a slash-command can act on: the reality director (the
// game state commands manipulate) and Reply, a private message back to the
// caller -- a personal log line, never the shared chat (so commands stay out of
// the general log). The same context is built in single-player (local director,
// local log) and on the co-op server (its director, a targeted send).
type CommandContext struct {
	// Mode is where the line is being dispatched (single-player or the co-op
	// server); Dispatch matches it against a command's Scope so a command never
	// checks the mode itself.
	Mode     GameMode
	Director *RealityDirector
	Reply    func(text string)

	// Caller is the invoking player's username -- used by commands like /revive
	// and /kill that default to acting on the caller when no target is given.
	Caller string

	// Kick disconnects the named player (host-only, enforced server-side). The
	// co-op server supplies it; the /kick command is ScopeCoop, so Dispatch never
	// reaches its Run outside co-op and this is always set when it does.
	Kick func(target string)
}

// CompletionContext is what Complete and a command's Suggest read to propose
// argument values: the current game Mode (so a command the mode would reject is
// never suggested), the live roster, and the asking player's own name (so /kick
// can drop it, mirroring its no-self-kick rule). Separate from CommandContext
// because completion runs on the typing client for hints, while dispatch runs
// where the command executes -- different sides, data, and lifetime.
type CompletionContext struct {
	Mode    GameMode
	Players func() []string
	Self    string
}

// Command is one slash-command. Run receives the whitespace-split arguments
// after the name (a command may take none, one, or several). Scope limits where
// it runs (default ScopeAny -- both modes).
type Command struct {
	Name string
	// Help is an i18n key for the one-line usage, resolved and listed by
	// /help. Argument placeholders follow the standard man-page notation:
	// <required>, [optional], and a|b|c for an enumerated choice inside
	// whichever bracket applies (e.g. <set|bump|show|set_default>). A literal
	// keyword the user types verbatim (not a placeholder) is spelled out
	// plain, never bracketed.
	Help  string
	Scope CommandScope
	Run   func(ctx CommandContext, args []string)

	// Suggest lists the candidate values for the argument at position argIndex
	// (0-based), for input completion only (the chat's ghost text + Tab), never
	// dispatch. args holds every token typed so far, including the partial one
	// being completed at args[argIndex] -- Suggest reads args[:argIndex] to see
	// which earlier arguments (e.g. the subcommand) it's completing after, the
	// same way Run reads its own args. Defined right in the command (like Run)
	// and reads live data off ctx, so a multi-arg command completes each
	// position differently (/ban's player at 0, its period at 1). nil, or nil
	// for a position, means no hint.
	Suggest func(ctx CompletionContext, args []string, argIndex int) []string
}

// CommandSet is the command registry: register more Commands to extend it. Both
// single-player and the co-op server dispatch through one of these.
type CommandSet struct {
	byName map[string]Command
}

func NewCommandSet() *CommandSet { return &CommandSet{byName: map[string]Command{}} }

func (s *CommandSet) Register(c Command) { s.byName[c.Name] = c }

// Complete returns the greyed-out suffix that finishes the partially typed line
// -- the one suggestion mechanism behind the chat's ghost text and Tab-complete.
// It completes the command name while it's being typed ("/k" -> "ick"), then the
// argument once a name and space are in ("/kick b" -> "ob"), picking the
// alphabetically-first match when several fit. Only commands whose Scope covers
// mode are offered, and argument candidates come from the command's Suggest fed
// with ctx. Returns "" when nothing matches or the line is already complete.
func (s *CommandSet) Complete(text string, ctx CompletionContext) string {
	if !strings.HasPrefix(strings.TrimLeft(text, " "), "/") {
		return ""
	}

	// Work on the raw text after the slash: a trailing space means "start of the
	// next token", which strings.Fields would swallow. Cut on the first space so a
	// present space (even trailing) puts us in argument mode.
	name, rest, typingArg := strings.Cut(strings.TrimPrefix(strings.TrimLeft(text, " "), "/"), " ")
	if !typingArg {
		if name == "" {
			return "" // a bare "/" -- wait for at least one character to match on
		}

		return firstMatch(s.names(ctx.Mode), name) // still typing the command name
	}

	cmd, ok := s.byName[name]
	if !ok || cmd.Suggest == nil || !cmd.Scope.allows(ctx.Mode) {
		return "" // unknown, out-of-mode, or no argument hints
	}

	// The tokens after the name are the args typed so far; the last one is the one
	// being typed now (its index picks which argument Suggest completes).
	args := strings.Split(rest, " ")
	argIndex := len(args) - 1

	return firstMatch(cmd.Suggest(ctx, args, argIndex), args[argIndex])
}

// firstMatch returns the completion suffix of the alphabetically-first candidate
// that starts with prefix (and is longer than it), or "" if none do. Matching is
// case-sensitive; command names and hero names are typed as shown.
func firstMatch(candidates []string, prefix string) string {
	sort.Strings(candidates)

	for _, c := range candidates {
		if len(c) > len(prefix) && strings.HasPrefix(c, prefix) {
			return c[len(prefix):]
		}
	}

	return ""
}

// IsCommand reports whether typed text is a slash-command rather than a chat
// message -- the seam where the app routes a submitted line to Dispatch instead
// of the chat log.
func IsCommand(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), "/")
}

// Dispatch parses a "/name arg arg..." line and runs the matching command in
// ctx.Mode. enabled gates the whole command system for the world: when off, any
// command gets the disabled notice instead of running. An unknown command, or
// one whose scope doesn't cover the mode, gets a private notice too. Every reply
// goes to ctx.Reply (personal), never the shared log.
func (s *CommandSet) Dispatch(text string, enabled bool, ctx CommandContext) {
	if !enabled {
		ctx.Reply(i18n.T("cmd.disabled"))

		return
	}

	fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(text), "/"))
	if len(fields) == 0 {
		return // a bare "/" -- nothing to run
	}

	cmd, ok := s.byName[fields[0]]
	if !ok {
		ctx.Reply(i18n.Tf("cmd.unknown", fields[0]))

		return
	}

	if !cmd.Scope.allows(ctx.Mode) {
		key := "cmd.only_coop"
		if cmd.Scope.requires() == ModeSinglePlayer {
			key = "cmd.only_single_player"
		}

		ctx.Reply(i18n.Tf(key, cmd.Name))

		return
	}

	cmd.Run(ctx, fields[1:])
}

// names is the registered command names runnable in mode, for suggestion
// matching -- so a command the current mode would reject is never suggested.
func (s *CommandSet) names(mode GameMode) []string {
	out := make([]string, 0, len(s.byName))
	for n, c := range s.byName {
		if c.Scope.allows(mode) {
			out = append(out, n)
		}
	}

	return out
}

// DefaultCommands is the built-in command set, shared by single-player and the
// co-op server so a command behaves identically in both.
func DefaultCommands() *CommandSet {
	s := NewCommandSet()

	s.Register(helpCommand(s))
	s.Register(kickCommand())
	s.Register(seedCommand())

	s.Register(
		playerTargetCommand("revive", "cmd.revive.help", func(pl *player.Player) { pl.Revive() }),
	)
	s.Register(playerTargetCommand("kill", "cmd.kill.help", func(pl *player.Player) { pl.Kill() }))

	s.Register(statsCommand())
	s.Register(buffCommand())

	s.Register(spawnPickupsCommand("rocks", pickup.Rock, "rocks"))
	s.Register(spawnPickupsCommand("coins", pickup.Coin, "coins"))
	s.Register(spawnPickupsCommand("hearts", pickup.Heart, "hearts"))

	s.Register(rerunCommand())

	return s
}

// kickCommand is /kick: disconnects a named player (host-only, ScopeCoop).
func kickCommand() Command {
	return Command{
		Name:  "kick",
		Help:  "cmd.kick.help",
		Scope: ScopeCoop,
		Run: func(ctx CommandContext, args []string) {
			// args are whitespace-split; rejoin so names with spaces work.
			name := strings.TrimSpace(strings.Join(args, " "))
			if name == "" {
				ctx.Reply(i18n.T("cmd.kick.usage"))

				return
			}

			ctx.Kick(name) // ScopeCoop guarantees Kick is set; server authorizes + replies
		},
		// One argument: a connected player's name, minus yourself (the server
		// rejects a self-kick, so don't offer it).
		Suggest: func(ctx CompletionContext, _ []string, argIndex int) []string {
			if argIndex != 0 || ctx.Players == nil {
				return nil
			}

			var out []string

			for _, name := range ctx.Players() {
				if !core.SameName(name, ctx.Self) {
					out = append(out, name)
				}
			}

			return out
		},
	}
}

// seedCommand is /seed: shows the current forest's Isaac-style seed string
// (the same run-defining code /rerun replays).
func seedCommand() Command {
	return Command{
		Name:  "seed",
		Help:  "cmd.seed.help",
		Scope: ScopeAny,
		Run: func(ctx CommandContext, _ []string) {
			if ctx.Director.Reality() != core.Forest {
				ctx.Reply(i18n.T("cmd.seed.forest_only"))

				return
			}

			ctx.Reply(ctx.Director.SeedString())
		},
	}
}

// rerunCommand is /rerun [seed]: restarts the current forest run, either with
// its own seed (same layout) or, given an argument, with that seed instead
// (parsed by parseSeed -- spaces and case ignored, so /seed's own output
// pastes back in unchanged).
func rerunCommand() Command {
	return Command{
		Name:  "rerun",
		Help:  "cmd.rerun.help",
		Scope: ScopeAny,
		Run: func(ctx CommandContext, args []string) {
			var seedStr string

			var seed int64

			if raw := strings.TrimSpace(strings.Join(args, " ")); raw != "" {
				var ok bool

				seedStr, seed, ok = parseSeed(raw)
				if !ok {
					ctx.Reply(i18n.T("cmd.rerun.bad_seed"))

					return
				}
			}

			// On success the director logs the shared "Rerunning..." line (the run
			// restarts for the whole party); only a misuse needs a private reply.
			if !ctx.Director.Rerun(seedStr, seed) {
				ctx.Reply(i18n.T("cmd.rerun.forest_only"))
			}
		},
	}
}

// findPlayer returns the player among players whose username case-insensitively
// matches name, or nil if none does.
func findPlayer(players []*player.Player, name string) *player.Player {
	for _, pl := range players {
		if core.SameName(pl.Username(), name) {
			return pl
		}
	}

	return nil
}

// playerTargetCommand builds a "/name [player]" command that finds the named
// player among ctx.Director.Players() -- defaulting to ctx.Caller when no
// argument is given -- and applies fn to it. Shared by /revive and /kill; only
// the effect differs.
func playerTargetCommand(name, help string, fn func(*player.Player)) Command {
	return Command{
		Name:  name,
		Help:  help,
		Scope: ScopeAny,
		Run: func(ctx CommandContext, args []string) {
			target := strings.TrimSpace(strings.Join(args, " "))
			if target == "" {
				target = ctx.Caller
			}

			pl := findPlayer(ctx.Director.Players(), target)
			if pl == nil {
				ctx.Reply(i18n.Tf("cmd.player_not_found", target))

				return
			}

			fn(pl)
			ctx.Reply(i18n.Tf("cmd."+name+".done", pl.Username()))
		},
		// One argument: a player's name, for completion; the live roster the same
		// way /kick's Suggest does (minus the self-exclusion -- targeting yourself
		// is the whole point of the no-arg form).
		Suggest: func(ctx CompletionContext, _ []string, argIndex int) []string {
			if argIndex != 0 || ctx.Players == nil {
				return nil
			}

			return ctx.Players()
		},
	}
}

// spawnPickupsCommand builds a debug/test command (plain text reply, no i18n
// key) named name that spawns n (default defaultSpawnCount, capped at
// maxSpawnCount) pickups of kind k clustered near the caller -- the shared
// shape behind /rocks and /coins; only the kind and the reply's noun differ.
func spawnPickupsCommand(name string, k pickup.Kind, noun string) Command {
	return Command{
		Name: name,
		Run: func(ctx CommandContext, args []string) {
			players := ctx.Director.Players()
			if len(players) == 0 {
				ctx.Reply("no player to spawn " + noun + " near")

				return
			}

			n := defaultSpawnCount

			if len(args) > 0 {
				if v, err := strconv.Atoi(args[0]); err == nil {
					n = v
				}
			}

			n = min(max(n, 1), maxSpawnCount)

			scene := ctx.Director.Scene()

			caller := findPlayer(players, ctx.Caller)
			if caller == nil {
				caller = players[0] // caller not resolved (e.g. Caller unset) -- fall back to anyone
			}

			origin := caller.Transform().Position

			for range n {
				it := pickup.New(k)
				it.Transform().Position = origin.Add(engine.Vector2{
					X: (rand.Float64()*2 - 1) * spawnJitter,
					Y: (rand.Float64()*2 - 1) * spawnJitter,
				})
				it.SetLife(debugPickupLifetime)
				scene.QueueAddChild(it)
			}

			ctx.Reply(fmt.Sprintf("spawned %d %s", n, noun))
		},
	}
}

// helpCommand is /help: with no argument it lists every command the current
// mode can run (each one's one-line Help, alphabetical); with a name it shows
// just that command's Help. It closes over the set so it reflects whatever's
// registered at dispatch time. Out of DefaultCommands to keep it uncomplicated.
func helpCommand(s *CommandSet) Command {
	return Command{
		Name:  "help",
		Help:  "cmd.help.help",
		Scope: ScopeAny,
		Run: func(ctx CommandContext, args []string) {
			if name := strings.TrimSpace(strings.Join(args, " ")); name != "" {
				cmd, ok := s.byName[name]
				if !ok || !cmd.Scope.allows(ctx.Mode) {
					ctx.Reply(i18n.Tf("cmd.unknown", name))

					return
				}

				// A command without a Help key still exists -- say so rather than
				// resolving an empty key to a blank line.
				if cmd.Help == "" {
					ctx.Reply(i18n.Tf("cmd.help.no_description", cmd.Name))

					return
				}

				ctx.Reply(i18n.T(cmd.Help))

				return
			}

			ctx.Reply(i18n.T("cmd.help.header"))

			names := s.names(ctx.Mode)
			sort.Strings(names)

			for _, n := range names {
				// No Help key: list at least the name so the command is discoverable.
				if h := s.byName[n].Help; h != "" {
					ctx.Reply(i18n.T(h))
				} else {
					ctx.Reply("/" + n)
				}
			}
		},
		// The one argument is a command name; complete against the mode's roster.
		Suggest: func(ctx CompletionContext, _ []string, argIndex int) []string {
			if argIndex != 0 {
				return nil
			}

			return s.names(ctx.Mode)
		},
	}
}
