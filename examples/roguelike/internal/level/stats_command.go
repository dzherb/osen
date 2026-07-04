package level

import (
	"strconv"
	"strings"

	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/player"
)

// The four /stats subcommands, named once to avoid repeating string literals
// across Run, statsSuggest, and statsActions.
const (
	statsActionShow       = "show"
	statsActionSet        = "set"
	statsActionBump       = "bump"
	statsActionSetDefault = "set_default"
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
// value", for the named player (the caller if omitted). Unlike /kick's target,
// [player] is exactly one token -- a stray extra word is a usage error, not an
// attempt to join it into a (nonexistent) multi-word name.
func statsShow(ctx CommandContext, args []string) {
	if len(args) > 1 {
		statsUsage(ctx, statsActionShow)

		return
	}

	pl, ok := statsTarget(ctx, statsArg(args, 0))
	if !ok {
		return
	}

	for _, f := range statFields {
		ctx.Reply(f.name + ": " + formatStatValue(f, f.get(pl)))
	}
}

// statsArg returns args[i], or "" if there's no such token -- args being
// short is the normal "omitted" case, not an error, throughout /stats.
func statsArg(args []string, i int) string {
	if i >= len(args) {
		return ""
	}

	return args[i]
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
// in whether v starts from 0 or the field's current value. [player] is one
// token, same as statsShow.
func statsSetOrBump(ctx CommandContext, action string, args []string) {
	if len(args) < 2 || len(args) > 3 {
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

	pl, ok := statsTarget(ctx, statsArg(args, 2))
	if !ok {
		return
	}

	if action == statsActionBump {
		v += f.get(pl)
	}

	f.set(pl, v)
	ctx.Reply(i18n.Tf("cmd.stats.done", pl.Username(), f.name, formatStatValue(f, f.get(pl))))
}

// statsSetDefault handles "set_default [stat] [player]": resets one named stat
// for a player, or (with no stat) every stat for a player, back to the
// DefaultStats/full-heal baseline. The player, too, defaults to the caller.
//
// With exactly one leftover token, it's ambiguous whether it's the stat or the
// player; resolved by trying it as a stat name first (the common case:
// "/stats set_default speed") and falling back to treating it as a player
// otherwise. A player whose name happens to match a stat name (e.g. "speed")
// can't be targeted this way with no stat given -- an edge case, not worth a
// disambiguation syntax for a debug command.
func statsSetDefault(ctx CommandContext, args []string) {
	if len(args) > 2 {
		statsUsage(ctx, statsActionSetDefault)

		return
	}

	if len(args) == 1 {
		if f, ok := findStatField(args[0]); ok {
			statsResetOne(ctx, f, "")

			return
		}

		statsResetAll(ctx, args[0])

		return
	}

	if len(args) == 2 {
		f, ok := findStatField(args[0])
		if !ok {
			ctx.Reply(i18n.Tf("cmd.stats.unknown_stat", args[0]))

			return
		}

		statsResetOne(ctx, f, args[1])

		return
	}

	statsResetAll(ctx, "")
}

func statsResetOne(ctx CommandContext, f statField, target string) {
	pl, ok := statsTarget(ctx, target)
	if !ok {
		return
	}

	f.set(pl, f.def)
	ctx.Reply(i18n.Tf("cmd.stats.done", pl.Username(), f.name, formatStatValue(f, f.get(pl))))
}

func statsResetAll(ctx CommandContext, target string) {
	pl, ok := statsTarget(ctx, target)
	if !ok {
		return
	}

	resetAllStats(pl)
	ctx.Reply(i18n.Tf("cmd.stats.reset_all", pl.Username()))
}

// statNames lists every stat's name, for Suggest.
func statNames() []string {
	names := make([]string, 0, len(statFields))
	for _, f := range statFields {
		names = append(names, f.name)
	}

	return names
}

// statsSuggest completes /stats' arguments, reading args[0] (the already-typed
// subcommand) to know what argIndex actually means: a stat name for
// set/bump/set_default, but a player name for show -- both live at index 1.
// set/bump's player, if given, is at index 3 (after stat and value); show and
// set_default's is at index 1 or 2 respectively. A value argument (set/bump's
// index 2) has no hint.
func statsSuggest(ctx CompletionContext, args []string, argIndex int) []string {
	if argIndex == 0 {
		return []string{statsActionSet, statsActionBump, statsActionShow, statsActionSetDefault}
	}

	switch statsArg(args, 0) {
	case statsActionShow:
		if argIndex == 1 {
			return statsPlayerNames(ctx)
		}
	case statsActionSet, statsActionBump:
		switch argIndex {
		case 1:
			return statNames()
		case 3:
			return statsPlayerNames(ctx)
		}
	case statsActionSetDefault:
		switch argIndex {
		case 1:
			return statNames()
		case 2:
			return statsPlayerNames(ctx)
		}
	}

	return nil
}

// statsPlayerNames is the live roster, for completing a [player] argument --
// the same source /kick and playerTargetCommand's Suggest read.
func statsPlayerNames(ctx CompletionContext) []string {
	if ctx.Players == nil {
		return nil
	}

	return ctx.Players()
}

// statsActions is every /stats subcommand, in the order the no-args/unknown-
// subcommand usage notice lists them.
var statsActions = []string{
	statsActionShow,
	statsActionSet,
	statsActionBump,
	statsActionSetDefault,
} //nolint:gochecknoglobals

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
			case "", statsActionShow:
				statsShow(ctx, rest)
			case statsActionSet:
				statsSetOrBump(ctx, statsActionSet, rest)
			case statsActionBump:
				statsSetOrBump(ctx, statsActionBump, rest)
			case statsActionSetDefault:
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
