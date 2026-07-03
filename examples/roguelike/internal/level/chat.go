package level

import (
	"image/color"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// ghostColor is the dim inline completion hint drawn after the typed text (the
// suffix Tab would fill in). Alpha-premultiplied (RGB == A), so ebiten's
// ColorScale actually renders it translucent instead of full white.
var ghostColor = color.RGBA{R: 0x66, G: 0x66, B: 0x66, A: 0x66}

// Chat is the in-world chat line: press the "chat" action (Enter) to open an
// input field, type a message, Enter again to send it (an empty line just
// closes). While open it captures the keyboard -- gameplay movement/attack/zoom
// go quiet via core.InputCaptured -- and pins the game log so the recent history
// stays fully visible instead of fading. It yields to an open pause menu
// (SuppressWhile), so the menu takes input priority.
//
// It lives in the Persistent bucket beside the game log it sits above, so it
// survives scene swaps. send delivers a finished line: single-player pushes it
// straight to the log, the co-op client ships it to the server (which broadcasts
// it back as a log line). Commands (/...) will hook in here next.
type Chat struct {
	engine.BaseNode

	open     bool
	field    core.TextField
	send     func(string)
	suppress func() bool         // while true (pause menu open), yield input + drawing
	complete func(string) string // ghost-text completion for the current line ("" = none)

	// Bash-style command recall (Up/Down). history is shared/owned by the app (per
	// world) so it survives reconnects; histIdx and draft are this open session's
	// browse state. histIdx == history.Len() means "not browsing" (showing draft).
	history *core.CmdHistory
	histIdx int
	draft   string
}

func NewChat(send func(string)) *Chat {
	c := engine.InitNode(&Chat{send: send, field: core.TextField{MaxLen: core.ChatMaxLen}})
	c.SetZIndex(zGameLog) // same band as the log; drawn after it (added later)
	c.SetName("Chat")

	return c
}

// SuppressWhile makes the chat yield (stop capturing keys, stop drawing the
// field, stop pinning the log) whenever fn returns true -- so an open pause menu
// takes input priority and its keypresses don't leak into the message.
func (c *Chat) SuppressWhile(fn func() bool) { c.suppress = fn }

// SuggestWith wires the completion source (typically CommandSet.Complete): given
// the current line it returns the suffix to show as ghost text and fill on Tab.
func (c *Chat) SuggestWith(fn func(string) string) { c.complete = fn }

// WithHistory wires the bash-style command-recall buffer walked by the Up/Down
// arrows. Owned by the app (per world), so it outlives a client rebuilt on
// reconnect. Only slash-commands are recorded (IsCommand), not chat messages.
func (c *Chat) WithHistory(h *core.CmdHistory) { c.history = h }

// IsOpen reports whether the chat is actively capturing input. False while
// suppressed, so callers (the log pin, the input gate) treat a chat hidden
// behind the menu as closed.
func (c *Chat) IsOpen() bool { return c.open && !c.suppressed() }

func (c *Chat) Update(float64) {
	if c.suppressed() {
		return // menu has priority; don't capture keys or open
	}

	if !c.open {
		if engine.IsActionJustPressed("chat") {
			c.open = true
			c.field.Text = ""
			c.resetRecall()
		}

		return
	}

	// Enter sends the line (empty just closes). Same key that opened it.
	if engine.IsActionJustPressed("chat") {
		if t := strings.TrimSpace(c.field.Text); t != "" {
			c.send(core.ClampChatText(t))

			// Record only commands, bash-style, for Up/Down recall next time.
			if c.history != nil && IsCommand(t) {
				c.history.Add(t)
			}
		}

		c.open = false

		return
	}

	// Tab fills in the current suggestion (command name or argument).
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		c.field.Text += c.suggestion()

		return
	}

	// Up/Down walk the command history (bash-style): Up goes older, Down newer,
	// past the newest restores the line you were typing.
	if inpututil.IsKeyJustPressed(ebiten.KeyArrowUp) {
		c.recallOlder()

		return
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyArrowDown) {
		c.recallNewer()

		return
	}

	c.field.Update()
}

func (c *Chat) Draw(screen *ebiten.Image) {
	if !c.IsOpen() {
		return
	}

	// Bottom-left, on the row the pinned log reserves for it (GameLog.Draw shifts
	// its history up by one line while open). One logLineH of margin keeps the
	// glyphs from clipping off the bottom edge.
	y := float64(screen.Bounds().Dy()) - logPad - logLineH

	// Typed text, then the greyed ghost suffix, then the blink cursor layered on
	// top at the boundary (over the first ghost glyph, or at the line end when
	// there's no ghost) -- so the completion never hides the cursor.
	engine.DrawText(
		screen,
		"> "+c.field.Text,
		engine.TextOptions{X: logPad, Y: y, Color: color.White},
	)

	x := logPad + engine.TextWidth("> "+c.field.Text)

	if ghost := c.suggestion(); ghost != "" {
		engine.DrawText(screen, ghost, engine.TextOptions{X: x, Y: y, Color: ghostColor})
	}

	if c.field.CursorOn() {
		engine.DrawText(screen, "_", engine.TextOptions{X: x, Y: y, Color: color.White})
	}
}

// suggestion is the current ghost-text suffix, or "" when there's no completer
// or nothing matches.
func (c *Chat) suggestion() string {
	if c.complete == nil {
		return ""
	}

	return c.complete(c.field.Text)
}

func (c *Chat) suppressed() bool { return c.suppress != nil && c.suppress() }

// resetRecall parks the history cursor past the newest entry (not browsing), for
// a freshly opened chat.
func (c *Chat) resetRecall() {
	if c.history != nil {
		c.histIdx = c.history.Len()
	}

	c.draft = ""
}

// recallOlder steps back to an older command (Up). The first step stashes the
// in-progress line so Down can bring it back.
func (c *Chat) recallOlder() {
	if c.history == nil || c.histIdx == 0 {
		return
	}

	if c.histIdx == c.history.Len() {
		c.draft = c.field.Text
	}

	c.histIdx--
	c.field.Text = c.history.At(c.histIdx)
}

// recallNewer steps toward a newer command (Down); past the newest it restores
// the stashed draft.
func (c *Chat) recallNewer() {
	if c.history == nil || c.histIdx >= c.history.Len() {
		return
	}

	c.histIdx++

	if c.histIdx == c.history.Len() {
		c.field.Text = c.draft

		return
	}

	c.field.Text = c.history.At(c.histIdx)
}
