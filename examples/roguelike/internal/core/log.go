package core

// LogKind is a game-log line's recipient scope, which also drives its colour.
// Visibility is enforced by the server (a personal line is sent only to its
// target's socket); the kind tells the client how to colour what it received.
// New scopes (party, system, combat) slot in here.
type LogKind uint8

const (
	LogGlobal   LogKind = iota // broadcast to everyone (joins, deaths): neutral colour
	LogPersonal                // addressed to one player (level-up, loot): highlighted
	LogCommand                 // local echo of a slash-command you typed: accent colour
)
