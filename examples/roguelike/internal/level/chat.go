package level

import (
	"image/color"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// ghostColor is the dim inline completion hint drawn after the typed text (the
// suffix Tab would fill in). Alpha-premultiplied (RGB == A), so ebiten's
// ColorScale actually renders it translucent instead of full white.
var ghostColor = color.RGBA{R: 0x66, G: 0x66, B: 0x66, A: 0x66}

// Chat is the in-world chat line: press the "chat" action (Enter) to open an
// input field, type a message, Enter again to send it (an empty line just
// closes, clearing the field either way). Slash also opens it, pre-filled
// with "/" (Terraria-style shortcut into typing a command). Escape closes it
// without sending, keeping the unsent text as a draft for the next time it's
// opened -- the one case where the field survives a close. While open it
// captures the keyboard -- gameplay movement/attack/zoom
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

	open            bool
	closedThisFrame bool // see JustClosed
	field           core.TextField
	send            func(string)
	suppress        func() bool         // while true (pause menu open), yield input + drawing
	complete        func(string) string // ghost-text completion for the current line ("" = none)
	onToggle        func(open bool)     // see PauseGame

	// Bash-style command recall (Up/Down). history is shared/owned by the app (per
	// world) so it survives reconnects; histIdx and draft are this open session's
	// browse state. histIdx == history.Len() means "not browsing" (showing draft).
	history *core.CmdHistory
	histIdx int
	draft   string
}

func NewChat(send func(string)) *Chat {
	c := engine.InitNode(&Chat{send: send, field: core.TextField{MaxLen: core.ChatMaxLen}})
	// One below the log's z so the gradient backdrop paints behind the log's
	// text instead of over it; the input row still reads on top fine since the
	// log leaves that reserved bottom row blank while pinned.
	c.SetZIndex(zGameLog - 1)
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

// PauseGame wires a callback fired whenever the chat opens or closes, so
// single-player can freeze Engine.Paused while typing (co-op leaves this
// unset -- it can't pause the authoritative server).
func (c *Chat) PauseGame(fn func(open bool)) { c.onToggle = fn }

// IsOpen reports whether the chat is actively capturing input. False while
// suppressed, so callers (the log pin, the input gate) treat a chat hidden
// behind the menu as closed.
func (c *Chat) IsOpen() bool { return c.open && !c.suppressed() }

// JustClosed reports whether the chat closed (however -- Escape, Enter, or an
// empty send) at some point during this very frame's Update. Chat and the
// pause menu share physical keys (Enter, Escape) between "open this" and
// "close that": whichever of the two runs second in a given tick would
// otherwise see the other already closed via its live IsOpen() and wrongly
// react to the same keypress (e.g. selecting "Resume" reopening chat, since
// closing the menu made chat's own Enter-to-open check pass). Combine
// IsOpen() || JustClosed() in the other overlay's SuppressWhile to close that
// race regardless of which node's Update happens to run first.
func (c *Chat) JustClosed() bool { return c.closedThisFrame }

func (c *Chat) Update(float64) {
	c.closedThisFrame = false

	if c.suppressed() {
		return // menu has priority; don't capture keys or open
	}

	if !c.open {
		c.tryOpen()

		return
	}

	// Escape closes without sending, keeping whatever was typed as a draft for
	// next time -- so an unexpected fight doesn't force you to send or erase
	// your half-typed line just to get back to the game.
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		c.setOpen(false)
		c.closedThisFrame = true

		return
	}

	// Enter sends the line (empty just closes). Same key that opened it.
	if engine.IsActionJustPressed("chat") {
		c.sendLine()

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

// chatBackdropLines is how many pinned log rows (plus the input row itself)
// the darkening gradient behind the chat spans, top to bottom.
const chatBackdropLines = logMaxLines + 1

func (c *Chat) Draw(screen *ebiten.Image) {
	if !c.IsOpen() {
		return
	}

	drawChatBackdrop(screen)

	s := core.UIScale(float64(screen.Bounds().Dy()))
	pad, lineH := logPad*s, logLineH*s

	// Bottom-left, on the row the pinned log reserves for it (GameLog.Draw shifts
	// its history up by one line while open). One logLineH of margin keeps the
	// glyphs from clipping off the bottom edge.
	y := float64(screen.Bounds().Dy()) - pad - lineH

	// Typed text, then the greyed ghost suffix, then the blink cursor layered on
	// top at the boundary (over the first ghost glyph, or at the line end when
	// there's no ghost) -- so the completion never hides the cursor.
	engine.DrawText(
		screen,
		"> "+c.field.Text,
		engine.TextOptions{X: pad, Y: y, Color: color.White},
	)

	x := pad + engine.TextWidth("> "+c.field.Text)

	if ghost := c.suggestion(); ghost != "" {
		engine.DrawText(screen, ghost, engine.TextOptions{X: x, Y: y, Color: ghostColor})
	}

	if c.field.CursorOn() {
		engine.DrawText(screen, "_", engine.TextOptions{X: x, Y: y, Color: color.White})
	}
}

// drawChatBackdrop darkens the screen behind the pinned log + input row with a
// soft gradient (transparent at the top, dark at the bottom) so the open chat
// reads as its own layer over the game rather than floating text on top of it.
// ebiten has no built-in gradient fill, so this fakes one with thin alpha-ramped
// strips -- cheap and good enough at this size.
func drawChatBackdrop(screen *ebiten.Image) {
	const (
		steps    = 50
		maxAlpha = 120 // out of 255, at the very bottom
	)

	w := float32(screen.Bounds().Dx())
	h := float32(chatBackdropLines) * logLineH
	top := float32(screen.Bounds().Dy()) - h

	// Snap edges to whole pixels and derive each strip's height from the gap
	// between consecutive edges (not a fixed stepH) so rounding can't leave a
	// 1px gap or overlap between strips -- either would blend twice and show
	// up as a dark seam.
	prevY := top

	for i := 1; i <= steps; i++ {
		y := top + h*float32(i)/steps
		alpha := uint8(maxAlpha * i / steps)

		vector.DrawFilledRect(screen, 0, prevY, w, y-prevY, color.RGBA{A: alpha}, false)

		prevY = y
	}
}

// tryOpen opens the chat on the "chat" action (Enter) or, Terraria-style, on
// "/" -- pre-filling the line with the slash so you land straight in a command.
func (c *Chat) tryOpen() {
	switch {
	case engine.IsActionJustPressed("chat"):
		c.setOpen(true)
		c.resetRecall()
	case inpututil.IsKeyJustPressed(ebiten.KeySlash):
		c.setOpen(true)
		c.field.Text = "/"
		c.resetRecall()
	}
}

// setOpen sets the open flag and fires onToggle (see PauseGame).
func (c *Chat) setOpen(open bool) {
	c.open = open

	if c.onToggle != nil {
		c.onToggle(open)
	}
}

// sendLine handles Enter while open: sends the trimmed line (empty or
// whitespace-only just closes), records commands for recall, then closes.
// Unlike Escape, Enter always clears the field -- a blank/whitespace line you
// deliberately submitted isn't kept around as a draft, symmetric with a real
// message always leaving the field empty after it's sent.
func (c *Chat) sendLine() {
	if t := strings.TrimSpace(c.field.Text); t != "" {
		c.send(core.ClampChatText(t))

		// Record only commands, bash-style, for Up/Down recall next time.
		if c.history != nil && IsCommand(t) {
			c.history.Add(t)
		}
	}

	c.field.Text = ""
	c.setOpen(false)
	c.closedThisFrame = true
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
