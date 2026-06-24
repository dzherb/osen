package game

import (
	"image/color"
	"os"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"osen/engine"
)

const menuLineH = 22 // vertical spacing between menu items

var menuItems = []string{"Resume", "Settings", "Restart", "Exit"}

// rebindable lists the gameplay actions the settings screen can remap, paired
// with a display label. ponytail: keyboard-only rebind to a single key (the
// engine still supports gamepad/mouse, just not editable here yet).
var rebindable = []struct {
	action, label string
}{
	{"move_up", "Move Up"},
	{"move_down", "Move Down"},
	{"move_left", "Move Left"},
	{"move_right", "Move Right"},
	{"attack", "Attack"},
}

type menuMode int

const (
	menuClosed menuMode = iota
	menuMain
	menuSettings
)

// PauseMenu is a persistent overlay that handles pause, settings (key
// rebinding) and global hotkeys. It lives in the Persistent bucket so it keeps
// updating while Engine.Paused freezes the gameplay scene.
//
// Pausing is gated by `pausable`: true in single-player, false in co-op -- a
// networked game can't freeze the authoritative server, so there the menu still
// opens for settings/restart/exit but never sets Engine.Paused. (Phase 4 passes
// false.)
type PauseMenu struct {
	engine.BaseNode

	eng      *engine.Engine
	pausable bool
	restart  func()

	mode      menuMode
	selected  int
	rebinding string // action currently capturing a key, "" if none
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

	// While capturing a key, the menu does nothing else: the next key pressed
	// becomes the new binding (Esc cancels).
	if m.rebinding != "" {
		m.captureKey()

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

		m.navigate(len(menuItems))

		if engine.IsActionJustPressed("ui_accept") {
			m.activateMain()
		}
	case menuSettings:
		if engine.IsActionJustPressed("pause") {
			m.setMode(menuMain)

			return
		}

		m.navigate(len(rebindable) + 1) // +1 for "Back"

		if engine.IsActionJustPressed("ui_accept") {
			m.activateSettings()
		}
	}
}

func (m *PauseMenu) Draw(screen *ebiten.Image) {
	if m.mode == menuClosed {
		return
	}

	w := float64(screen.Bounds().Dx())
	h := float64(screen.Bounds().Dy())

	fillRect(screen, 0, 0, w, h, color.RGBA{A: 160}) // dim the scene behind

	x := w/2 - 90
	y := h/2 - 48

	switch m.mode {
	case menuClosed:
	case menuMain:
		engine.DrawText(screen, "PAUSED", engine.TextOptions{X: x, Y: y - menuLineH})

		for i, item := range menuItems {
			m.drawRow(screen, x, y, i, item)
		}
	case menuSettings:
		engine.DrawText(screen, "SETTINGS", engine.TextOptions{X: x, Y: y - menuLineH})

		for i, rb := range rebindable {
			value := keyName(rb.action)
			if m.rebinding == rb.action {
				value = "press a key..."
			}

			m.drawRow(screen, x, y, i, rb.label+":  "+value)
		}

		m.drawRow(screen, x, y, len(rebindable), "Back")
	}
}

// setMode switches screens, resets the cursor, and freezes/unfreezes the scene
// (only when pausable).
func (m *PauseMenu) setMode(mode menuMode) {
	m.mode = mode
	m.selected = 0

	if m.pausable {
		m.eng.Paused = mode != menuClosed
	}
}

func (m *PauseMenu) navigate(count int) {
	switch {
	case engine.IsActionJustPressed("menu_up"):
		m.selected = (m.selected - 1 + count) % count
	case engine.IsActionJustPressed("menu_down"):
		m.selected = (m.selected + 1) % count
	}
}

func (m *PauseMenu) activateMain() {
	switch m.selected {
	case 0: // Resume
		m.setMode(menuClosed)
	case 1: // Settings
		m.setMode(menuSettings)
	case 2: // Restart
		m.restart()
		m.setMode(menuClosed)
	case 3: // Exit
		os.Exit(0) // ponytail: hard exit; the engine has no quit hook. Fine for a demo.
	}
}

func (m *PauseMenu) activateSettings() {
	if m.selected < len(rebindable) {
		m.rebinding = rebindable[m.selected].action // start capturing a key

		return
	}

	m.setMode(menuMain) // "Back"
}

// captureKey waits for the next key press and binds it to the action being
// rebound, replacing its previous keys. Esc cancels without changing anything.
func (m *PauseMenu) captureKey() {
	if engine.IsActionJustPressed("pause") {
		m.rebinding = ""

		return
	}

	keys := inpututil.AppendJustPressedKeys(nil)
	if len(keys) == 0 {
		return
	}

	engine.Set(m.rebinding, engine.Binding{Keys: []ebiten.Key{keys[0]}})
	m.rebinding = ""
}

func (m *PauseMenu) drawRow(screen *ebiten.Image, x, y float64, i int, text string) {
	clr := color.Color(color.RGBA{R: 190, G: 190, B: 190, A: 255})
	prefix := "   "

	if i == m.selected {
		clr = color.White
		prefix = " > "
	}

	engine.DrawText(screen, prefix+text, engine.TextOptions{
		X: x, Y: y + float64(i)*menuLineH, Color: clr,
	})
}

// keyName is the display name of the first key bound to action ("—" if none).
func keyName(action string) string {
	b := engine.Bound(action)
	if len(b.Keys) == 0 {
		return "—"
	}

	return b.Keys[0].String()
}
