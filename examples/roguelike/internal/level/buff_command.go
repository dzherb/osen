package level

import (
	"strconv"
	"strings"

	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/player"
)

// Debug-only tuning for /buff set -- exercising the mechanism (stacking,
// expiry, merge rules), not a gameplay lever like /stats.
const (
	buffTestDPS       = 2.0
	buffTestHPS       = 2.0
	buffTestDuration  = 5.0
	buffTestSpeedMult = 2.0
)

const (
	buffActionSet   = "set"
	buffActionClear = "clear"
	buffActionShow  = "show"
)

// buffType binds one /buff-settable type to its core.BuffKind and how to build
// a fresh instance of it on a given player.
type buffType struct {
	kind  core.BuffKind
	build func(pl *player.Player) core.Buff
}

// buffTypes is every type /buff set|clear can name. The display/parse name
// comes from core.BuffKind.String(), so there's one spelling to keep in sync,
// not two.
var buffTypes = []buffType{ //nolint:gochecknoglobals
	{core.BuffBurning, func(pl *player.Player) core.Buff {
		return core.NewBurning(&pl.Health, buffTestDPS, buffTestDuration)
	}},
	{core.BuffRegen, func(pl *player.Player) core.Buff {
		return core.NewRegen(&pl.Health, buffTestHPS, buffTestDuration, false)
	}},
	{core.BuffFrozen, func(*player.Player) core.Buff {
		return core.Buff{Kind: core.BuffFrozen, Duration: buffTestDuration}
	}},
	{core.BuffLevitate, func(*player.Player) core.Buff {
		return core.Buff{Kind: core.BuffLevitate, Duration: buffTestDuration}
	}},
	{core.BuffSpeed, func(pl *player.Player) core.Buff {
		return core.NewStatMod(core.BuffSpeed, &pl.Stats.Speed, buffTestSpeedMult, buffTestDuration)
	}},
}

// findBuffType looks up a /buff type by name, case-insensitively.
func findBuffType(name string) (buffType, bool) {
	for _, t := range buffTypes {
		if strings.EqualFold(t.kind.String(), name) {
			return t, true
		}
	}

	return buffType{}, false
}

// buffTypeNames lists every /buff type name, for Suggest.
func buffTypeNames() []string {
	names := make([]string, 0, len(buffTypes))
	for _, t := range buffTypes {
		names = append(names, t.kind.String())
	}

	return names
}

// buffUsage replies with the one-line usage grammar for a single /buff action.
func buffUsage(ctx CommandContext, action string) {
	ctx.Reply(i18n.T("cmd.buff.usage." + action))
}

// buffShow handles "show [player]": every active buff, one per line, as
// "kind (duration)", for the named player (the caller if omitted).
func buffShow(ctx CommandContext, args []string) {
	if len(args) > 1 {
		buffUsage(ctx, buffActionShow)

		return
	}

	pl, ok := statsTarget(ctx, statsArg(args, 0))
	if !ok {
		return
	}

	active := pl.Active()
	if len(active) == 0 {
		ctx.Reply(i18n.Tf("cmd.buff.none", pl.Username()))

		return
	}

	for _, b := range active {
		dur := "permanent"
		if !b.Permanent {
			dur = strconv.FormatFloat(b.Duration, 'f', 1, 64) + "s"
		}

		ctx.Reply(i18n.Tf("cmd.buff.line", pl.Username(), b.Kind.String(), dur))
	}
}

// buffSet handles "set <type> [player]": applies that debug buff to the
// target (the caller if omitted).
func buffSet(ctx CommandContext, args []string) {
	if len(args) < 1 || len(args) > 2 {
		buffUsage(ctx, buffActionSet)

		return
	}

	t, ok := findBuffType(args[0])
	if !ok {
		ctx.Reply(i18n.Tf("cmd.buff.unknown_type", args[0]))

		return
	}

	pl, ok := statsTarget(ctx, statsArg(args, 1))
	if !ok {
		return
	}

	pl.Apply(t.build(pl))
	ctx.Reply(i18n.Tf("cmd.buff.applied", pl.Username(), t.kind.String()))
}

// buffClear handles "clear [type] [player]": drops one named buff, or (with no
// type) every buff, from the target. With exactly one leftover token, resolved
// the same way /stats set_default disambiguates -- try it as a type first,
// fall back to treating it as the player name.
func buffClear(ctx CommandContext, args []string) {
	if len(args) > 2 {
		buffUsage(ctx, buffActionClear)

		return
	}

	if len(args) == 0 {
		buffClearAll(ctx, "")

		return
	}

	if len(args) == 1 {
		if t, ok := findBuffType(args[0]); ok {
			buffClearOne(ctx, t, "")

			return
		}

		buffClearAll(ctx, args[0])

		return
	}

	t, ok := findBuffType(args[0])
	if !ok {
		ctx.Reply(i18n.Tf("cmd.buff.unknown_type", args[0]))

		return
	}

	buffClearOne(ctx, t, args[1])
}

func buffClearOne(ctx CommandContext, t buffType, target string) {
	pl, ok := statsTarget(ctx, target)
	if !ok {
		return
	}

	pl.Remove(t.kind)
	ctx.Reply(i18n.Tf("cmd.buff.cleared", pl.Username(), t.kind.String()))
}

func buffClearAll(ctx CommandContext, target string) {
	pl, ok := statsTarget(ctx, target)
	if !ok {
		return
	}

	pl.Clear()
	ctx.Reply(i18n.Tf("cmd.buff.cleared_all", pl.Username()))
}

// buffSuggest completes /buff's arguments: a type at index 1 for set/clear (a
// player at 1 for show, or 2 for set/clear), mirroring statsSuggest.
func buffSuggest(ctx CompletionContext, args []string, argIndex int) []string {
	if argIndex == 0 {
		return []string{buffActionSet, buffActionClear, buffActionShow}
	}

	switch statsArg(args, 0) {
	case buffActionShow:
		if argIndex == 1 {
			return statsPlayerNames(ctx)
		}
	case buffActionSet, buffActionClear:
		switch argIndex {
		case 1:
			return buffTypeNames()
		case 2:
			return statsPlayerNames(ctx)
		}
	}

	return nil
}

// buffCommand is /buff: "set <type> [player]" applies a debug buff (fixed
// test tuning, see buffTest* consts); "clear [type] [player]" drops one or
// all of them; "show [player]" (or no argument) lists what's active. Every
// form's [player] defaults to the caller, same as /stats.
func buffCommand() Command {
	return Command{
		Name:  "buff",
		Help:  "cmd.buff.help",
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
			case "", buffActionShow:
				buffShow(ctx, rest)
			case buffActionSet:
				buffSet(ctx, rest)
			case buffActionClear:
				buffClear(ctx, rest)
			default:
				for _, a := range []string{buffActionSet, buffActionClear, buffActionShow} {
					buffUsage(ctx, a)
				}
			}
		},
		Suggest: buffSuggest,
	}
}
