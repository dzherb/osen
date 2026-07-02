package core

import "osen/examples/roguelike/internal/i18n"

// LogKind is a game-log line's recipient scope, which also drives its colour.
// Visibility is enforced by the server (a personal line is sent only to its
// target's socket); the kind tells the client how to colour what it received.
// New scopes (party, system, combat) slot in here.
type LogKind uint8

const (
	LogGlobal   LogKind = iota // broadcast to everyone (joins, deaths): neutral colour
	LogPersonal                // addressed to one player (level-up, loot): highlighted
)

// AnnounceDeath emits the death lines for the player named name, the one place
// that owns the wording and who-sees-what: the victim always gets a personal
// "You died" (as in single-player), everyone else the global "<name> died". The
// sinks deliver a line in the current mode -- a local log push in single-player
// (toOthers nil: there is no one else), targeted/broadcast sends on the co-op
// server -- so neither call site repeats the rule.
func AnnounceDeath(name string, toVictim, toOthers func(text string)) {
	toVictim(i18n.T("hero.you_died"))

	if toOthers != nil {
		toOthers(i18n.Tf("hero.died", name))
	}
}
