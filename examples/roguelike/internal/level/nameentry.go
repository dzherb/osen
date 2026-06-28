package level

import (
	"image/color"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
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
	text     string
	onSubmit func(string)
	suppress func() bool // while true (e.g. the pause menu is open), yield input + drawing
}

func NewNameEntry(onSubmit func(string)) *NameEntry {
	n := engine.InitNode(&NameEntry{onSubmit: onSubmit})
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
	n.text = ""
}

// IsOpen reports whether the prompt is capturing input (gameplay is blocked).
func (n *NameEntry) IsOpen() bool { return n.open }

func (n *NameEntry) Update(float64) {
	if !n.open || n.suppressed() {
		return
	}

	if engine.IsActionJustPressed("ui_accept") {
		if strings.TrimSpace(n.text) == "" {
			return // refuse to submit an empty name
		}

		n.onSubmit(n.text)
		n.open = false

		return
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) && n.text != "" {
		n.text = n.text[:len(n.text)-1]
	}

	if len(n.text) < nameEntryMax {
		n.text += string(ebiten.AppendInputChars(nil))
	}
}

func (n *NameEntry) Draw(screen *ebiten.Image) {
	if !n.open || n.suppressed() {
		return
	}

	w := float64(screen.Bounds().Dx())
	h := float64(screen.Bounds().Dy())

	core.FillRect(screen, 0, 0, w, h, color.RGBA{A: 200}) // dim the scene behind

	x := w/2 - 90
	y := h/2 - 24

	engine.DrawText(screen, "Name your hero:", engine.TextOptions{X: x, Y: y})
	engine.DrawText(screen, "> "+n.text+"_", engine.TextOptions{
		X: x, Y: y + menuLineH, Color: color.White,
	})
	engine.DrawText(screen, "Enter to confirm", engine.TextOptions{
		X: x, Y: y + menuLineH*3, Color: color.RGBA{R: 140, G: 140, B: 140, A: 255},
	})
}

func (n *NameEntry) suppressed() bool { return n.suppress != nil && n.suppress() }
