package world

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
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
}

type logLine struct {
	text string
	kind core.LogKind
	age  float64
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

	lines []logLine
}

func NewGameLog() *GameLog {
	g := engine.InitNode(&GameLog{})
	g.SetZIndex(zGameLog)
	g.SetName("GameLog")

	return g
}

// Push appends a line, trimming to the newest logMaxLines.
func (g *GameLog) Push(text string, kind core.LogKind) {
	g.lines = append(g.lines, logLine{text: text, kind: kind})

	if len(g.lines) > logMaxLines {
		g.lines = g.lines[len(g.lines)-logMaxLines:]
	}
}

// Update ages each line and drops the fully-faded ones.
func (g *GameLog) Update(dt float64) {
	kept := g.lines[:0]

	for _, l := range g.lines {
		l.age += dt
		if l.age < logHold+logFade {
			kept = append(kept, l)
		}
	}

	g.lines = kept
}

func (g *GameLog) Draw(screen *ebiten.Image) {
	bottom := float64(screen.Bounds().Dy()) - logPad - logLineH

	// Oldest..newest; the newest sits on the bottom row, older ones stack up.
	for i, l := range g.lines {
		y := bottom - float64(len(g.lines)-1-i)*logLineH

		engine.DrawText(screen, l.text, engine.TextOptions{
			X:     logPad,
			Y:     y,
			Color: fadeColor(logColors[l.kind], lineAlpha(l.age)),
		})
	}
}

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

// DeathWatcher pushes a death line to the log the first time its player dies.
// Single-player only: the co-op server detects deaths and sends the line over
// the wire instead (the client has no authoritative combat to watch).
type DeathWatcher struct {
	engine.BaseNode

	player    *player.Player
	log       *GameLog
	announced bool
}

func newDeathWatcher(p *player.Player, log *GameLog) *DeathWatcher {
	w := engine.InitNode(&DeathWatcher{player: p, log: log})
	w.SetName("DeathWatcher")

	return w
}

func (w *DeathWatcher) Update(float64) {
	if !w.announced && w.player.IsDead() {
		w.announced = true
		// Single-player: only the victim (you), so no global line.
		core.AnnounceDeath(w.player.Username(), func(text string) {
			w.log.Push(text, core.LogPersonal)
		}, nil)
	}
}
