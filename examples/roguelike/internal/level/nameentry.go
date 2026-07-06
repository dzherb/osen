package level

import (
	"image/color"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
)

// nameEntryMax caps the typed name (matches the server's clamp).
const nameEntryMax = 16

// NameEntry is a one-shot overlay shown on a client the first time it enters a
// world: type a hero name, Enter submits it (empty keeps the random default).
// It lives in the Persistent bucket like the pause menu, and the client blocks
// gameplay input while it's open. onSubmit ships the chosen name to the server.
type NameEntry struct {
	engine.BaseNode

	open     bool
	errKey   string // i18n key of an error to show above the field (e.g. name taken); "" = none
	field    core.TextField
	onSubmit func(string)
	suppress func() bool // while true (e.g. the pause menu is open), yield input + drawing
}

func NewNameEntry(onSubmit func(string)) *NameEntry {
	n := engine.InitNode(
		&NameEntry{onSubmit: onSubmit, field: core.TextField{MaxLen: nameEntryMax}},
	)
	n.SetName("NameEntry")

	return n
}

// SuppressWhile makes the prompt yield (stop capturing keys and stop drawing)
// whenever fn returns true -- used so an open pause menu takes input priority and
// its keypresses don't leak into the name field.
func (n *NameEntry) SuppressWhile(fn func() bool) { n.suppress = fn }

// Open shows the prompt with an empty field.
func (n *NameEntry) Open() {
	n.open = true
	n.errKey = ""
	n.field.Text = ""
}

// Reject re-opens the prompt after the server refused the chosen name, keeping the
// typed text so the player can edit it, and shows errKey (an i18n key) above it.
func (n *NameEntry) Reject(errKey string) {
	n.open = true
	n.errKey = errKey
}

// IsOpen reports whether the prompt is capturing input (gameplay is blocked).
func (n *NameEntry) IsOpen() bool { return n.open }

func (n *NameEntry) Update(float64) {
	if !n.open || n.suppressed() {
		return
	}

	if engine.IsActionJustPressed("ui_accept") {
		if strings.TrimSpace(n.field.Text) == "" {
			return // refuse to submit an empty name
		}

		n.onSubmit(n.field.Text)
		n.open = false
		n.errKey = "" // clear last error; a fresh reject re-sets it

		return
	}

	n.field.Update()
}

func (n *NameEntry) Draw(screen *ebiten.Image) {
	if !n.open || n.suppressed() {
		return
	}

	w := float64(screen.Bounds().Dx())
	h := float64(screen.Bounds().Dy())

	core.FillRect(screen, 0, 0, w, h, color.RGBA{A: 200}) // dim the scene behind

	s := core.UIScale(h)
	lineH := menuLineH * s
	x := w/2 - 90*s
	y := h/2 - 24*s

	engine.DrawText(screen, i18n.T("name.prompt"), engine.TextOptions{X: x, Y: y})
	engine.DrawText(screen, "> "+n.field.Render(), engine.TextOptions{
		X: x, Y: y + lineH, Color: color.White,
	})

	if n.errKey != "" {
		engine.DrawText(screen, i18n.T(n.errKey), engine.TextOptions{
			X: x, Y: y + lineH*2, Color: color.RGBA{R: 220, G: 80, B: 80, A: 255},
		})
	}

	engine.DrawText(screen, i18n.T("name.confirm"), engine.TextOptions{
		X: x, Y: y + lineH*3, Color: color.RGBA{R: 140, G: 140, B: 140, A: 255},
	})
}

func (n *NameEntry) suppressed() bool { return n.suppress != nil && n.suppress() }
