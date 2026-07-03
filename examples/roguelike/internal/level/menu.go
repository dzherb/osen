package level

import (
	"image/color"
	"os"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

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

// rebindable lists the gameplay actions the settings screen can remap, paired
// with a display label. ponytail: keyboard-only rebind to a single key (the
// engine still supports gamepad/mouse, just not editable here yet).
var rebindable = []struct { //nolint:gochecknoglobals
	action, labelKey string
}{
	{"move_up", "controls.move_up"},
	{"move_down", "controls.move_down"},
	{"move_left", "controls.move_left"},
	{"move_right", "controls.move_right"},
	{"attack", "controls.attack"},
}

// Selectable render resolutions. Changing one sets the engine's logical
// resolution (Layout), so it takes effect in fullscreen too -- not just the
// window size. 4:3 fills the room top-to-bottom; 16:9 shows the full room width
// with a shorter vertical band (the camera scrolls vertically).
var resolutions = []struct { //nolint:gochecknoglobals
	w, h int
}{
	{640, 480},   // 4:3 (startup)
	{960, 720},   // 4:3
	{1280, 960},  // 4:3
	{1280, 720},  // 16:9
	{1600, 900},  // 16:9
	{1920, 1080}, // 16:9
}

type menuMode int

const (
	menuClosed menuMode = iota
	menuMain
	menuSettings
	menuControls
)

// Settings-page row indices.
const (
	settingControls = iota
	settingFullscreen
	settingResolution
	settingLanguage
	settingBack
)

// PauseMenu is a persistent overlay that handles pause, settings (key rebinding)
// and global hotkeys. It lives in the Persistent bucket so it keeps updating
// while Engine.Paused freezes the gameplay scene.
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

	mode      menuMode
	selected  int
	rebinding string // action currently capturing a key, "" if none
}

// resolutionIndex is the chosen entry in resolutions, shared process-wide.
// Resolution is really a property of the OS window (one per process), not of any
// one Engine, so it lives here rather than in a PauseMenu field: a new session
// (single-player, co-op client) applies the current pick when it builds its
// Engine, instead of resetting to the 640x480 default. 0 == the startup size.
var resolutionIndex int //nolint:gochecknoglobals

// ResolutionSize is the current logical render size. The main menu (which has no
// Engine/camera) uses it for Layout so it renders at the chosen size too.
func ResolutionSize() (w, h int) {
	r := resolutions[resolutionIndex]

	return r.w, r.h
}

// ApplyResolution sets eng's logical resolution + the window to the current pick
// and re-centers its camera. Whoever builds an Engine calls this so the choice
// carries across sessions; the pause menu calls it again when the player cycles
// the setting.
func ApplyResolution(eng *engine.Engine) {
	r := resolutions[resolutionIndex]

	eng.ScreenWidth, eng.ScreenHeight = r.w, r.h

	if eng.Camera != nil {
		eng.Camera.Offset = engine.Vector2{X: float64(r.w) / 2, Y: float64(r.h) / 2}

		// Bump zoom to the new minimum right away: while the menu is open the
		// (paused) CameraRig isn't running to do it, so a wider view could
		// otherwise peek past the walls behind the overlay.
		if minZ := minZoom(float64(r.w), float64(r.h)); eng.Camera.Zoom < minZ {
			eng.Camera.Zoom = minZ
		}
	}

	ebiten.SetWindowSize(r.w, r.h)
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
	if m.suppress != nil && m.suppress() {
		return
	}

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

		m.navigate(len(menuItems()))

		if engine.IsActionJustPressed("ui_accept") {
			m.activateMain()
		}
	case menuSettings:
		if engine.IsActionJustPressed("pause") {
			m.setMode(menuMain)

			return
		}

		m.navigate(settingBack + 1)

		if engine.IsActionJustPressed("ui_accept") {
			m.activateSettings()
		}
	case menuControls:
		if engine.IsActionJustPressed("pause") {
			m.setMode(menuSettings)

			return
		}

		m.navigate(len(rebindable) + 1) // +1 for "Back"

		if engine.IsActionJustPressed("ui_accept") {
			m.activateControls()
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

	x := w/2 - 90
	y := h/2 - 48

	switch m.mode {
	case menuClosed:
	case menuMain:
		engine.DrawText(screen, i18n.T("pause.title"), engine.TextOptions{X: x, Y: y - menuLineH})

		for i, item := range menuItems() {
			m.drawRow(screen, x, y, i, item)
		}
	case menuSettings:
		engine.DrawText(
			screen,
			i18n.T("settings.title"),
			engine.TextOptions{X: x, Y: y - menuLineH},
		)

		res := resolutions[resolutionIndex]

		m.drawRow(screen, x, y, settingControls, i18n.T("settings.controls"))
		m.drawRow(
			screen,
			x,
			y,
			settingFullscreen,
			i18n.Tf("settings.fullscreen", onOff(ebiten.IsFullscreen())),
		)
		m.drawRow(screen, x, y, settingResolution, i18n.Tf("settings.resolution", res.w, res.h))
		m.drawRow(screen, x, y, settingLanguage, i18n.Tf("settings.language", i18n.T("lang.name")))
		m.drawRow(screen, x, y, settingBack, i18n.T("menu.back"))
	case menuControls:
		engine.DrawText(
			screen,
			i18n.T("controls.title"),
			engine.TextOptions{X: x, Y: y - menuLineH},
		)

		for i, rb := range rebindable {
			value := keyName(rb.action)
			if m.rebinding == rb.action {
				value = i18n.T("controls.press_key")
			}

			m.drawRow(screen, x, y, i, i18n.T(rb.labelKey)+":  "+value)
		}

		m.drawRow(screen, x, y, len(rebindable), i18n.T("menu.back"))
	}
}

// IsOpen reports whether the menu is showing. In co-op (pausable=false) the
// scene keeps simulating, so the client uses this to block gameplay input while
// the player is navigating the menu.
func (m *PauseMenu) IsOpen() bool { return m.mode != menuClosed }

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
	case 2: // Main Menu
		m.setMode(menuClosed)
		m.toMenu()
	case 3: // Exit
		os.Exit(0) // ponytail: hard exit; the engine has no quit hook. Fine for a demo.
	}
}

func (m *PauseMenu) activateSettings() {
	switch m.selected {
	case settingControls:
		m.setMode(menuControls)
	case settingFullscreen:
		ebiten.SetFullscreen(!ebiten.IsFullscreen())
	case settingResolution:
		resolutionIndex = (resolutionIndex + 1) % len(resolutions)
		ApplyResolution(m.eng)
	case settingLanguage:
		i18n.SetLang(i18n.NextLang())
	case settingBack:
		m.setMode(menuMain)
	}
}

// activateControls handles the controls page: pick an action to rebind, or Back.
func (m *PauseMenu) activateControls() {
	if m.selected < len(rebindable) {
		m.rebinding = rebindable[m.selected].action // start capturing a key

		return
	}

	m.setMode(menuSettings) // "Back"
}

func onOff(b bool) string {
	if b {
		return i18n.T("settings.on")
	}

	return i18n.T("settings.off")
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
		return i18n.T("controls.unbound")
	}

	return b.Keys[0].String()
}
