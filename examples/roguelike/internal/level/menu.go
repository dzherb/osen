package level

import (
	"image/color"
	"os"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
)

const menuLineH = 22 // vertical spacing between menu items

// menuItems is a func, not a global slice, so the language can change at
// runtime (settings screen) without the labels staying frozen at init.
func menuItems() []string {
	return []string{
		i18n.T("pause.resume"),
		i18n.T("pause.settings"),
		i18n.T("pause.main_menu"),
		i18n.T("pause.exit"),
	}
}

type menuMode int

const (
	menuClosed menuMode = iota
	menuMain
)

// PauseMenu is a persistent overlay that handles pause, settings (via a shared
// SettingsMenu) and global hotkeys. It lives in the Persistent bucket so it
// keeps updating while Engine.Paused freezes the gameplay scene.
//
// Pausing is gated by `pausable`: true in single-player, false in co-op -- a
// networked game can't freeze the authoritative server, so there the menu still
// opens for settings/restart/exit but never sets Engine.Paused.
type PauseMenu struct {
	engine.BaseNode

	eng      *engine.Engine
	pausable bool
	toMenu   func()      // return to the main menu (kills the host server if any)
	suppress func() bool // while true (e.g. disconnect screen up), yield input + drawing

	mode            menuMode
	closedThisFrame bool // see JustClosed
	selected        int
	settings        *SettingsMenu // non-nil while the settings screen is up
}

func NewPauseMenu(eng *engine.Engine, pausable bool, toMenu func()) *PauseMenu {
	m := engine.InitNode(&PauseMenu{eng: eng, pausable: pausable, toMenu: toMenu})
	m.SetName("PauseMenu")

	return m
}

// SuppressWhile makes the menu yield (stop handling input and stop drawing) while
// fn is true, so a higher-priority overlay (the disconnect screen) takes over and
// Esc can't reopen the pause menu behind it.
func (m *PauseMenu) SuppressWhile(fn func() bool) { m.suppress = fn }

func (m *PauseMenu) Update(float64) {
	m.closedThisFrame = false

	if m.suppress != nil && m.suppress() {
		return
	}

	// Global hotkey, always live: toggle the engine debug overlay.
	if engine.IsActionJustPressed("debug") {
		m.eng.Debug = !m.eng.Debug
	}

	if engine.IsActionJustPressed("debug-shapes") {
		m.eng.DebugShapes = !m.eng.DebugShapes
	}

	if m.settings != nil {
		m.settings.Update()

		return
	}

	switch m.mode {
	case menuClosed:
		if engine.IsActionJustPressed("pause") {
			m.setMode(menuMain)
		}
	case menuMain:
		if engine.IsActionJustPressed("pause") {
			m.setMode(menuClosed)

			return
		}

		m.selected = menuNavigate(m.selected, len(menuItems()))

		if engine.IsActionJustPressed("ui_accept") {
			m.activateMain()
		}
	}
}

func (m *PauseMenu) Draw(screen *ebiten.Image) {
	if m.mode == menuClosed || (m.suppress != nil && m.suppress()) {
		return
	}

	w := float64(screen.Bounds().Dx())
	h := float64(screen.Bounds().Dy())

	core.FillRect(screen, 0, 0, w, h, color.RGBA{A: 160}) // dim the scene behind

	if m.settings != nil {
		m.settings.Draw(screen)

		return
	}

	s := core.UIScale(h)
	x := w/2 - 90*s
	y := h/2 - 48*s

	engine.DrawText(
		screen,
		i18n.T("pause.title"),
		engine.TextOptions{X: x, Y: y - menuLineH*s},
	)

	for i, item := range menuItems() {
		drawMenuRow(screen, x, y, i, m.selected, item, s)
	}
}

// IsOpen reports whether the menu is showing. In co-op (pausable=false) the
// scene keeps simulating, so the client uses this to block gameplay input while
// the player is navigating the menu.
func (m *PauseMenu) IsOpen() bool { return m.mode != menuClosed }

// JustClosed reports whether the menu closed (Resume, main-menu, or Escape) at
// some point during this very frame's Update. The menu and chat share physical
// keys (Escape, Enter) between "open this" and "close that": whichever runs
// second in a given tick would otherwise see the other already closed via its
// live IsOpen() and wrongly react to the same keypress (e.g. selecting
// "Resume" reopening chat on the same Enter that closed the menu). Combine
// IsOpen() || JustClosed() in the other overlay's SuppressWhile to close that
// race regardless of which node's Update happens to run first.
func (m *PauseMenu) JustClosed() bool { return m.closedThisFrame }

// setMode switches screens, resets the cursor, and freezes/unfreezes the scene
// (only when pausable).
func (m *PauseMenu) setMode(mode menuMode) {
	if mode == menuClosed && m.mode != menuClosed {
		m.closedThisFrame = true
	}

	m.mode = mode
	m.selected = 0

	if m.pausable {
		m.eng.Paused = mode != menuClosed
	}
}

func (m *PauseMenu) activateMain() {
	switch m.selected {
	case 0: // Resume
		m.setMode(menuClosed)
	case 1: // Settings
		m.settings = NewSettingsMenu(m.eng, func() { m.settings = nil })
	case 2: // Main Menu
		m.setMode(menuClosed)
		m.toMenu()
	case 3: // Exit
		os.Exit(0) // ponytail: hard exit; the engine has no quit hook. Fine for a demo.
	}
}
