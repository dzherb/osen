package level

import (
	"strings"

	"osen/examples/roguelike/internal/i18n"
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
	Director *RealityDirector
	Reply    func(text string)

	// Kick disconnects the named player (host-only, enforced server-side). The
	// co-op server supplies it; the /kick command is ScopeCoop, so Dispatch never
	// reaches its Run outside co-op and this is always set when it does.
	Kick func(target string)
}

// Command is one slash-command. Run receives the whitespace-split arguments
// after the name (a command may take none, one, or several). Scope limits where
// it runs (default ScopeAny -- both modes).
type Command struct {
	Name  string
	Help  string // one-line usage, for a future /help
	Scope CommandScope
	Run   func(ctx CommandContext, args []string)
}

// CommandSet is the command registry: register more Commands to extend it. Both
// single-player and the co-op server dispatch through one of these.
type CommandSet struct {
	byName map[string]Command
}

func NewCommandSet() *CommandSet { return &CommandSet{byName: map[string]Command{}} }

func (s *CommandSet) Register(c Command) { s.byName[c.Name] = c }

// IsCommand reports whether typed text is a slash-command rather than a chat
// message -- the seam where the app routes a submitted line to Dispatch instead
// of the chat log.
func IsCommand(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), "/")
}

// Dispatch parses a "/name arg arg..." line and runs the matching command in
// mode. enabled gates the whole command system for the world: when off, any
// command gets the disabled notice instead of running. An unknown command, or
// one whose scope doesn't cover mode, gets a private notice too. Every reply
// goes to ctx.Reply (personal), never the shared log.
func (s *CommandSet) Dispatch(text string, enabled bool, mode GameMode, ctx CommandContext) {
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

	if !cmd.Scope.allows(mode) {
		key := "cmd.only_coop"
		if cmd.Scope.requires() == ModeSinglePlayer {
			key = "cmd.only_single_player"
		}

		ctx.Reply(i18n.Tf(key, cmd.Name))

		return
	}

	cmd.Run(ctx, fields[1:])
}

// DefaultCommands is the built-in command set, shared by single-player and the
// co-op server so a command behaves identically in both.
func DefaultCommands() *CommandSet {
	s := NewCommandSet()

	s.Register(Command{
		Name:  "kick",
		Help:  "/kick <name> — disconnect a player (host only, co-op)",
		Scope: ScopeCoop,
		Run: func(ctx CommandContext, args []string) {
			// args are whitespace-split; rejoin so names with spaces work.
			name := strings.TrimSpace(strings.Join(args, " "))
			if name == "" {
				ctx.Reply(i18n.T("cmd.kick_usage"))

				return
			}

			ctx.Kick(name) // ScopeCoop guarantees Kick is set; server authorizes + replies
		},
	})

	s.Register(Command{
		Name:  "rerun",
		Help:  "/rerun — restart the current forest run with the same layout",
		Scope: ScopeAny,
		Run: func(ctx CommandContext, _ []string) {
			// On success the director logs the shared "Rerunning..." line (the run
			// restarts for the whole party); only a misuse needs a private reply.
			if !ctx.Director.Rerun() {
				ctx.Reply(i18n.T("cmd.rerun_forest_only"))
			}
		},
	})

	return s
}
