package level

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
)

func disconnectItems() []string {
	return []string{i18n.T("disconnect.reconnect"), i18n.T("pause.main_menu")}
}

// DisconnectScreen is a persistent overlay shown when the server goes silent. It
// covers the scene with a "connection lost" message and two choices: reconnect
// (rebuild the client against the same address) or return to the main menu.
type DisconnectScreen struct {
	engine.BaseNode

	shown    bool
	selected int

	onReconnect func()
	onMenu      func()
}

func NewDisconnectScreen(onReconnect, onMenu func()) *DisconnectScreen {
	d := engine.InitNode(&DisconnectScreen{onReconnect: onReconnect, onMenu: onMenu})
	d.SetName("DisconnectScreen")

	return d
}

// Show displays the screen. Idempotent: re-calling while already shown keeps the
// current selection (detection fires once, but this guards against re-entry).
func (d *DisconnectScreen) Show() {
	if d.shown {
		return
	}

	d.shown = true
	d.selected = 0
}

// IsShown reports whether the overlay is up; the client uses it to block gameplay
// input while disconnected.
func (d *DisconnectScreen) IsShown() bool { return d.shown }

func (d *DisconnectScreen) Update(float64) {
	if !d.shown {
		return
	}

	switch {
	case engine.IsActionJustPressed("menu_up"):
		d.selected = (d.selected - 1 + len(disconnectItems())) % len(disconnectItems())
	case engine.IsActionJustPressed("menu_down"):
		d.selected = (d.selected + 1) % len(disconnectItems())
	}

	if engine.IsActionJustPressed("ui_accept") {
		d.activate()
	}
}

func (d *DisconnectScreen) Draw(screen *ebiten.Image) {
	if !d.shown {
		return
	}

	w := float64(screen.Bounds().Dx())
	h := float64(screen.Bounds().Dy())

	core.FillRect(screen, 0, 0, w, h, color.RGBA{R: 12, G: 12, B: 16, A: 230})

	s := core.UIScale(h)
	lineH := menuLineH * s
	x := w/2 - 90*s
	y := h/2 - 48*s

	engine.DrawText(
		screen,
		i18n.T("disconnect.title"),
		engine.TextOptions{X: x, Y: y - lineH*2},
	)
	engine.DrawText(screen, i18n.T("disconnect.message"), engine.TextOptions{
		X: x, Y: y - lineH, Color: color.RGBA{R: 140, G: 140, B: 140, A: 255},
	})

	for i, item := range disconnectItems() {
		clr := color.Color(color.RGBA{R: 190, G: 190, B: 190, A: 255})
		prefix := "   "

		if i == d.selected {
			clr = color.White
			prefix = " > "
		}

		engine.DrawText(screen, prefix+item, engine.TextOptions{
			X: x, Y: y + float64(i)*lineH, Color: clr,
		})
	}
}

// activate runs the selected choice. Split from Update (which reads global input)
// so the dispatch is testable headless.
func (d *DisconnectScreen) activate() {
	if d.selected == 0 {
		d.onReconnect()
	} else {
		d.onMenu()
	}
}
