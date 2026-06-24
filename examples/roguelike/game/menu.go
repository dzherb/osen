package game

import (
	"image/color"
	"os"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

const menuLineH = 22 // vertical spacing between menu items

var menuItems = []string{"Resume", "Restart", "Exit"}

// PauseMenu is a persistent overlay that handles pause and global hotkeys. It
// lives in the Persistent bucket so it keeps updating while Engine.Paused
// freezes the gameplay scene.
//
// Pausing is gated by `pausable`: true in single-player, false in co-op -- a
// networked game can't freeze the authoritative server, so there the menu still
// opens for restart/exit but never sets Engine.Paused. (Phase 4 passes false.)
type PauseMenu struct {
	engine.BaseNode

	eng      *engine.Engine
	pausable bool
	restart  func()

	open     bool
	selected int
}

func NewPauseMenu(eng *engine.Engine, pausable bool, restart func()) *PauseMenu {
	m := engine.InitNode(&PauseMenu{eng: eng, pausable: pausable, restart: restart})
	m.SetName("PauseMenu")

	return m
}

func (m *PauseMenu) Update(float64) {
	// Global hotkey, always live: toggle the engine debug overlay.
	if engine.IsActionJustPressed("debug") {
		m.eng.Debug = !m.eng.Debug
	}

	if engine.IsActionJustPressed("pause") {
		m.toggle()
	}

	if !m.open {
		return
	}

	switch {
	case engine.IsActionJustPressed("move_up"):
		m.selected = (m.selected - 1 + len(menuItems)) % len(menuItems)
	case engine.IsActionJustPressed("move_down"):
		m.selected = (m.selected + 1) % len(menuItems)
	case engine.IsActionJustPressed("ui_accept"):
		m.activate()
	}
}

func (m *PauseMenu) Draw(screen *ebiten.Image) {
	if !m.open {
		return
	}

	w := float64(screen.Bounds().Dx())
	h := float64(screen.Bounds().Dy())

	fillRect(screen, 0, 0, w, h, color.RGBA{A: 160}) // dim the frozen scene

	x := w/2 - 48
	y := h/2 - 36

	engine.DrawText(screen, "PAUSED", engine.TextOptions{X: x, Y: y - menuLineH})

	for i, item := range menuItems {
		clr := color.Color(color.RGBA{R: 190, G: 190, B: 190, A: 255})
		prefix := "   "

		if i == m.selected {
			clr = color.White
			prefix = " > "
		}

		engine.DrawText(screen, prefix+item, engine.TextOptions{
			X: x, Y: y + float64(i)*menuLineH, Color: clr,
		})
	}
}

// toggle opens/closes the menu. It only freezes the scene when pausable; in
// co-op the menu is usable but gameplay keeps running.
func (m *PauseMenu) toggle() {
	m.open = !m.open
	m.selected = 0

	if m.pausable {
		m.eng.Paused = m.open
	}
}

func (m *PauseMenu) activate() {
	switch m.selected {
	case 0: // Resume
		m.toggle()
	case 1: // Restart
		m.restart()
		m.toggle()
	case 2: // Exit
		os.Exit(0) // ponytail: hard exit; the engine has no quit hook. Fine for a demo.
	}
}
