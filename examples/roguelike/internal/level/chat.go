package level

import (
	"image/color"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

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
	suppress func() bool // while true (pause menu open), yield input + drawing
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
		}

		return
	}

	// Enter sends the line (empty just closes). Same key that opened it.
	if engine.IsActionJustPressed("chat") {
		if t := strings.TrimSpace(c.field.Text); t != "" {
			c.send(core.ClampChatText(t))
		}

		c.open = false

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

	engine.DrawText(screen, "> "+c.field.Render(), engine.TextOptions{
		X: logPad, Y: y, Color: color.White,
	})
}

func (c *Chat) suppressed() bool { return c.suppress != nil && c.suppress() }
