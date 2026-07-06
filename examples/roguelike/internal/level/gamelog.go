package level

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/player"
)

// Game-log layout/timing (Terraria-style scrolling log, bottom-left).
const (
	logMaxLines = 10   // only the newest this many are kept/drawn
	logHold     = 10.0 // seconds a line stays fully visible
	logFade     = 0.8  // seconds it then takes to fade out
	logLineH    = 18   // vertical spacing between lines
	logPad      = 8    // margin from the screen edges
	zGameLog    = -1   // within the Persistent bucket: below the pause overlay (z 0)
)

// logColors maps a line's recipient scope to its colour: global lines read
// neutral, personal lines (addressed to you) stand out.
var logColors = map[core.LogKind]color.RGBA{ //nolint:gochecknoglobals
	core.LogGlobal:   {R: 220, G: 220, B: 225, A: 255},
	core.LogPersonal: {R: 235, G: 225, B: 90, A: 255},
	core.LogCommand:  {R: 120, G: 200, B: 230, A: 255},
}

type logLine struct {
	name      string     // coloured sender prefix (chat lines); "" for system lines
	nameColor color.RGBA // the name's colour (player-id derived); unused when name is ""
	text      string     // the message body, or the whole line for a system line
	kind      core.LogKind
	age       float64
}

// GameLog is the scrolling game log: a screen-space overlay in the bottom-left,
// newest line at the bottom. It holds the most recent logMaxLines lines; each
// fades out after logHold seconds. Push from anywhere holding the node (the SP
// DeathWatcher, the co-op client on a server log message).
//
// It lives in the SceneManager's Persistent bucket, not a scene, so the log
// survives level changes/restarts within a session (a co-op session spans many
// floors). Create it once at startup and pass it to the floor builders.
type GameLog struct {
	engine.BaseNode

	lines  []logLine
	pinned func() bool // while true (chat open), hold the history fully visible
}

func NewGameLog() *GameLog {
	g := engine.InitNode(&GameLog{})
	g.SetZIndex(zGameLog)
	g.SetName("GameLog")

	return g
}

// PinWhile keeps the log fully visible (no aging, no fade) whenever fn returns
// true -- wired to the chat's IsOpen, so opening the chat brings the recent
// history back even after the lines would have faded out.
func (g *GameLog) PinWhile(fn func() bool) { g.pinned = fn }

// Push appends a system line (joins, deaths) in its kind colour.
func (g *GameLog) Push(text string, kind core.LogKind) {
	g.push(logLine{text: text, kind: kind})
}

// PushChat appends a chat line: the sender's name in nameColor (its player-id
// colour), then the body in the neutral global colour.
func (g *GameLog) PushChat(name string, nameColor color.RGBA, body string) {
	g.push(logLine{name: name, nameColor: nameColor, text: body, kind: core.LogGlobal})
}

// PushCommand echoes a slash-command you just typed: the sender's name in
// nameColor, then the command text (as typed) in the accent LogCommand colour.
// Local-only -- other players never see your commands.
func (g *GameLog) PushCommand(name string, nameColor color.RGBA, text string) {
	g.push(logLine{name: name, nameColor: nameColor, text: text, kind: core.LogCommand})
}

// localLog is the single-player Log: one local player, so Broadcast and To both
// push to the on-screen log, and ToOthers is a no-op (there is no one else).
type localLog struct{ log *GameLog }

// NewLocalLog adapts a GameLog to the single-player Log.
func NewLocalLog(g *GameLog) Log { return localLog{log: g} }

func (w localLog) Broadcast(text string, kind core.LogKind)            { w.log.Push(text, kind) }
func (w localLog) To(_ *player.Player, text string, kind core.LogKind) { w.log.Push(text, kind) }
func (w localLog) ToOthers(*player.Player, string, core.LogKind)       {}

// Update ages each line for the fade. Lines are kept (not dropped) so opening
// the chat can show the last logMaxLines again even after they faded out -- the
// fade is purely a draw-time alpha, and Push caps the backlog.
func (g *GameLog) Update(dt float64) {
	if g.isPinned() {
		return // chat open: freeze the fade so the history holds steady
	}

	for i := range g.lines {
		g.lines[i].age += dt
	}
}

func (g *GameLog) Draw(screen *ebiten.Image) {
	s := core.UIScale(float64(screen.Bounds().Dy()))
	lineH := logLineH * s

	bottom := float64(screen.Bounds().Dy()) - logPad*s - lineH

	pinned := g.isPinned()
	if pinned {
		bottom -= lineH // reserve the bottom row for the chat input field
	}

	// Oldest..newest; the newest sits on the bottom row, older ones stack up.
	for i, l := range g.lines {
		y := bottom - float64(len(g.lines)-1-i)*lineH

		alpha := lineAlpha(l.age)
		if pinned {
			alpha = 1 // chat open: every line at full opacity, regardless of age
		}

		g.drawLine(screen, l, y, alpha, s)
	}
}

// drawLine draws one log row at y, faded by alpha. A chat line draws its sender
// name in the name colour, then ": body" in the neutral line colour; a system
// line is just the text.
func (g *GameLog) drawLine(screen *ebiten.Image, l logLine, y, alpha, s float64) {
	body := l.text
	x := logPad * s

	if l.name != "" {
		engine.DrawText(screen, l.name, engine.TextOptions{
			X: x, Y: y, Color: fadeColor(l.nameColor, alpha),
		})

		x += engine.TextWidth(l.name)
		body = ": " + body
	}

	engine.DrawText(screen, body, engine.TextOptions{
		X: x, Y: y, Color: fadeColor(logColors[l.kind], alpha),
	})
}

func (g *GameLog) push(l logLine) {
	g.lines = append(g.lines, l)

	if len(g.lines) > logMaxLines {
		g.lines = g.lines[len(g.lines)-logMaxLines:]
	}
}

func (g *GameLog) isPinned() bool { return g.pinned != nil && g.pinned() }

// lineAlpha is 1 while the line holds, then eases smoothly to 0 over logFade.
func lineAlpha(age float64) float64 {
	if age <= logHold {
		return 1
	}

	return 1 - engine.EaseOutQuad(core.Clamp01((age-logHold)/logFade))
}

// fadeColor scales a colour by alpha in premultiplied form, so text.Draw fades
// the whole glyph (not just leaves a faint outline).
func fadeColor(c color.RGBA, a float64) color.RGBA {
	return color.RGBA{
		R: uint8(float64(c.R) * a),
		G: uint8(float64(c.G) * a),
		B: uint8(float64(c.B) * a),
		A: uint8(float64(c.A) * a),
	}
}

// DeathWatcher announces its player's death the first time it dies, through the
// mode's Log: the victim gets a personal "You died", everyone else a global
// "<name> died" (in single-player there is no one else, so only the victim
// line). It re-arms on revive, so a later run announces again. This is the one
// place death wording -- and any future post-death logic -- lives, shared by
// single-player and the co-op server, which attaches one per player.
type DeathWatcher struct {
	engine.BaseNode

	player    *player.Player
	log       Log
	announced bool
}

func NewDeathWatcher(p *player.Player, log Log) *DeathWatcher {
	w := engine.InitNode(&DeathWatcher{player: p, log: log})
	w.SetName("DeathWatcher")

	return w
}

func (w *DeathWatcher) Update(float64) {
	if !w.player.IsDead() {
		w.announced = false // revived (or never died): re-arm for the next death

		return
	}

	if w.announced {
		return
	}

	w.announced = true
	w.log.To(w.player, i18n.T("hero.you_died"), core.LogPersonal)
	w.log.ToOthers(w.player, i18n.Tf("hero.died", w.player.Username()), core.LogGlobal)
}
