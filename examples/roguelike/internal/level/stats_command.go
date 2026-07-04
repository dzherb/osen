package level

import (
	"strconv"
	"strings"

	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/player"
)

// statField binds one debug-adjustable number on a Player -- either a
// player.Stats field or the current/max HP on the embedded core.Health -- to a
// lowercase name /stats can parse. get/set read and write through the field
// (isInt just controls how it's printed); def is the DefaultStats/full-heal
// baseline set_default restores.
type statField struct {
	name  string
	isInt bool
	get   func(pl *player.Player) float64
	set   func(pl *player.Player, v float64)
	def   float64
}

// statFields is every stat /stats can read/write. HP and MaxHP double up:
// MaxHP mirrors into Health.Max (and clamps current HP down if it shrank) since
// Stats.MaxHP itself is only read once at Player construction.
var statFields = []statField{ //nolint:gochecknoglobals
	{
		name: "hp", isInt: true,
		get: func(pl *player.Player) float64 { return float64(pl.HP) },
		set: func(pl *player.Player, v float64) {
			pl.HP = max(0, min(int(v), pl.Max))
		},
		def: float64(player.DefaultStats.MaxHP),
	},
	{
		name: "maxhp", isInt: true,
		get: func(pl *player.Player) float64 { return float64(pl.Stats.MaxHP) },
		set: func(pl *player.Player, v float64) {
			n := max(1, int(v))
			pl.Stats.MaxHP = n
			pl.Max = n
			pl.HP = min(pl.HP, n)
		},
		def: float64(player.DefaultStats.MaxHP),
	},
	{
		name: "speed",
		get:  func(pl *player.Player) float64 { return pl.Stats.Speed },
		set:  func(pl *player.Player, v float64) { pl.Stats.Speed = v },
		def:  player.DefaultStats.Speed,
	},
	{
		name: "iframes",
		get:  func(pl *player.Player) float64 { return pl.Stats.IFrames },
		set:  func(pl *player.Player, v float64) { pl.Stats.IFrames = v },
		def:  player.DefaultStats.IFrames,
	},
	{
		name: "attackdamage", isInt: true,
		get: func(pl *player.Player) float64 { return float64(pl.Stats.AttackDamage) },
		set: func(pl *player.Player, v float64) { pl.Stats.AttackDamage = int(v) },
		def: float64(player.DefaultStats.AttackDamage),
	},
	{
		name: "attackreach",
		get:  func(pl *player.Player) float64 { return pl.Stats.AttackReach },
		set:  func(pl *player.Player, v float64) { pl.Stats.AttackReach = v },
		def:  player.DefaultStats.AttackReach,
	},
	{
		name: "attackcd",
		get:  func(pl *player.Player) float64 { return pl.Stats.AttackCD },
		set:  func(pl *player.Player, v float64) { pl.Stats.AttackCD = v },
		def:  player.DefaultStats.AttackCD,
	},
	{
		name: "hitknockback",
		get:  func(pl *player.Player) float64 { return pl.Stats.HitKnockback },
		set:  func(pl *player.Player, v float64) { pl.Stats.HitKnockback = v },
		def:  player.DefaultStats.HitKnockback,
	},
	{
		name: "mass",
		get:  func(pl *player.Player) float64 { return pl.Stats.Mass },
		set:  func(pl *player.Player, v float64) { pl.Stats.Mass = v },
		def:  player.DefaultStats.Mass,
	},
}

// findStatField looks up a stat by name, case-insensitively.
func findStatField(name string) (statField, bool) {
	for _, f := range statFields {
		if strings.EqualFold(f.name, name) {
			return f, true
		}
	}

	return statField{}, false
}

// formatStatValue prints an int-backed stat without a decimal point.
func formatStatValue(f statField, v float64) string {
	if f.isInt {
		return strconv.Itoa(int(v))
	}

	return strconv.FormatFloat(v, 'g', -1, 64)
}

// resetAllStats restores every Stats field to player.DefaultStats and fully
// heals -- the no-argument form of /stats set_default. Done as one struct
// assignment (not a loop over statFields) so MaxHP and HP land in the right
// order regardless of the current values.
func resetAllStats(pl *player.Player) {
	pl.Stats = player.DefaultStats
	pl.Max = player.DefaultStats.MaxHP
	pl.HP = pl.Max
}

// statsTarget resolves a /stats target: name defaults to ctx.Caller when
// empty, then is looked up in the live roster (like playerTargetCommand). On a
// miss it sends the shared not-found notice itself and returns ok=false, so
// every /stats subcommand can just `pl, ok := statsTarget(...); if !ok return`.
func statsTarget(ctx CommandContext, name string) (*player.Player, bool) {
	if name == "" {
		name = ctx.Caller
	}

	pl := findPlayer(ctx.Director.Players(), name)
	if pl == nil {
		ctx.Reply(i18n.Tf("cmd.player_not_found", name))

		return nil, false
	}

	return pl, true
}

// statsShow handles "show [player]": every stat, one per line, as "name:
// value", for the named player (the caller if omitted).
func statsShow(ctx CommandContext, args []string) {
	pl, ok := statsTarget(ctx, strings.TrimSpace(strings.Join(args, " ")))
	if !ok {
		return
	}

	for _, f := range statFields {
		ctx.Reply(f.name + ": " + formatStatValue(f, f.get(pl)))
	}
}

// statsUsage replies with the one-line usage grammar for a single /stats
// action ("cmd.stats.usage.<action>"), following the man-page convention:
// <placeholder> is required, [placeholder] is optional, and a literal keyword
// (set, bump, ...) is spelled out plainly since it's not a placeholder at all.
func statsUsage(ctx CommandContext, action string) {
	ctx.Reply(i18n.T("cmd.stats.usage." + action))
}

// statsSetOrBump handles "set <stat> <value> [player]" (assign) and "bump
// <stat> <delta> [player]" (add to the current value) -- the two only differ
// in whether v starts from 0 or the field's current value. The player name,
// when present, always follows the required stat and value.
func statsSetOrBump(ctx CommandContext, action string, args []string) {
	if len(args) < 2 {
		statsUsage(ctx, action)

		return
	}

	f, ok := findStatField(args[0])
	if !ok {
		ctx.Reply(i18n.Tf("cmd.stats.unknown_stat", args[0]))

		return
	}

	v, err := strconv.ParseFloat(args[1], 64)
	if err != nil {
		statsUsage(ctx, action)

		return
	}

	pl, ok := statsTarget(ctx, strings.TrimSpace(strings.Join(args[2:], " ")))
	if !ok {
		return
	}

	if action == "bump" {
		v += f.get(pl)
	}

	f.set(pl, v)
	ctx.Reply(i18n.Tf("cmd.stats.done", pl.Username(), f.name, formatStatValue(f, f.get(pl))))
}

// statsSetDefault handles "set_default [stat] [player]": resets one named stat
// for a player, or (with no stat) every stat for a player, back to the
// DefaultStats/full-heal baseline. The player, too, defaults to the caller.
//
// The stat name and player name are both optional, so a single leftover token
// is ambiguous; it's resolved by trying it as a stat name first (the common
// case: "/stats set_default speed") and falling back to treating the whole
// remainder as a player name otherwise. A player whose name happens to match a
// stat name (e.g. "speed") can't be targeted this way -- an edge case, not
// worth a disambiguation syntax for a debug command.
func statsSetDefault(ctx CommandContext, args []string) {
	if len(args) == 0 {
		pl, ok := statsTarget(ctx, "")
		if !ok {
			return
		}

		resetAllStats(pl)
		ctx.Reply(i18n.Tf("cmd.stats.reset_all", pl.Username()))

		return
	}

	if f, ok := findStatField(args[0]); ok {
		pl, ok := statsTarget(ctx, strings.TrimSpace(strings.Join(args[1:], " ")))
		if !ok {
			return
		}

		f.set(pl, f.def)
		ctx.Reply(i18n.Tf("cmd.stats.done", pl.Username(), f.name, formatStatValue(f, f.get(pl))))

		return
	}

	pl, ok := statsTarget(ctx, strings.TrimSpace(strings.Join(args, " ")))
	if !ok {
		return
	}

	resetAllStats(pl)
	ctx.Reply(i18n.Tf("cmd.stats.reset_all", pl.Username()))
}

// statsSuggest completes /stats' arguments: the subcommand at index 0, a stat
// name at index 1 (set/bump/set_default all take one there -- show's index 1
// is really a player name, left unhinted). Trailing player-name args have no
// hint either, mirroring playerTargetCommand's single-argument Suggest.
func statsSuggest(_ CompletionContext, argIndex int) []string {
	switch argIndex {
	case 0:
		return []string{"set", "bump", "show", "set_default"}
	case 1:
		names := make([]string, 0, len(statFields))
		for _, f := range statFields {
			names = append(names, f.name)
		}

		return names
	default:
		return nil
	}
}

// statsActions is every /stats subcommand, in the order the no-args/unknown-
// subcommand usage notice lists them.
var statsActions = []string{"show", "set", "bump", "set_default"} //nolint:gochecknoglobals

// statsCommand is /stats: no-argument (or "show") lists a player's current
// stats; "set"/"bump" write or add to one; "set_default" restores one stat, or
// all of them, to the DefaultStats baseline. Every form takes an optional
// trailing player name, defaulting to the caller, mirroring /revive and
// /kill's playerTargetCommand.
func statsCommand() Command {
	return Command{
		Name:  "stats",
		Help:  "cmd.stats.help",
		Scope: ScopeAny,
		Run: func(ctx CommandContext, args []string) {
			sub := ""
			if len(args) > 0 {
				sub = args[0]
			}

			var rest []string
			if len(args) > 1 {
				rest = args[1:]
			}

			switch sub {
			case "", "show":
				statsShow(ctx, rest)
			case "set":
				statsSetOrBump(ctx, "set", rest)
			case "bump":
				statsSetOrBump(ctx, "bump", rest)
			case "set_default":
				statsSetDefault(ctx, rest)
			default:
				// Unrecognized action -- show every form, not just one guess.
				for _, a := range statsActions {
					statsUsage(ctx, a)
				}
			}
		},
		Suggest: statsSuggest,
	}
}
