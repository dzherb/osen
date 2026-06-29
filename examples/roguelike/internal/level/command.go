package level

import "strings"

// CommandContext is what a slash-command can act on: the reality director (the
// game state commands manipulate) and Reply, a private message back to the
// caller -- a personal log line, never the shared chat (so commands stay out of
// the general log). The same context is built in single-player (local director,
// local log) and on the co-op server (its director, a targeted send).
type CommandContext struct {
	Director *RealityDirector
	Reply    func(text string)
}

// Command is one slash-command. Run receives the whitespace-split arguments
// after the name (a command may take none, one, or several).
type Command struct {
	Name string
	Help string // one-line usage, for a future /help
	Run  func(ctx CommandContext, args []string)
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

// Dispatch parses a "/name arg arg..." line and runs the matching command.
// enabled gates the whole command system for the world: when off, any command
// gets the disabled notice instead of running. An unknown command gets a private
// notice too. Every reply goes to ctx.Reply (personal), never the shared log.
func (s *CommandSet) Dispatch(text string, enabled bool, ctx CommandContext) {
	if !enabled {
		ctx.Reply("commands are disabled in this world")

		return
	}

	fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(text), "/"))
	if len(fields) == 0 {
		return // a bare "/" -- nothing to run
	}

	cmd, ok := s.byName[fields[0]]
	if !ok {
		ctx.Reply("unknown command: " + fields[0])

		return
	}

	cmd.Run(ctx, fields[1:])
}

// DefaultCommands is the built-in command set, shared by single-player and the
// co-op server so a command behaves identically in both.
func DefaultCommands() *CommandSet {
	s := NewCommandSet()

	s.Register(Command{
		Name: "rerun",
		Help: "/rerun — restart the current forest run with the same layout",
		Run: func(ctx CommandContext, _ []string) {
			// On success the director logs the shared "Rerunning..." line (the run
			// restarts for the whole party); only a misuse needs a private reply.
			if !ctx.Director.Rerun() {
				ctx.Reply("/rerun only works in the forest")
			}
		},
	})

	return s
}
