package level

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
)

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

// resolutionIndex is the chosen entry in resolutions, shared process-wide.
// Resolution is really a property of the OS window (one per process), not of any
// one Engine, so it lives here rather than in a menu field: a new session
// (single-player, co-op client) applies the current pick when it builds its
// Engine, instead of resetting to the 640x480 default. 0 == the startup size.
var resolutionIndex int //nolint:gochecknoglobals

// ResolutionSize is the current logical render size. The main menu (which has no
// Engine/camera) uses it for Layout so it renders at the chosen size too.
func ResolutionSize() (w, h int) {
	r := resolutions[resolutionIndex]

	return r.w, r.h
}

// ApplyResolution sets the logical resolution + the window to the current pick
// and re-centers the camera. Whoever builds an Engine calls this so the choice
// carries across sessions; the settings screen calls it again when the player
// cycles the setting. eng is nil when called from the main menu (no camera).
func ApplyResolution(eng *engine.Engine) {
	r := resolutions[resolutionIndex]

	rebuildDefaultFont(float64(r.h))

	if eng != nil {
		eng.ScreenWidth, eng.ScreenHeight = r.w, r.h

		if eng.Camera != nil {
			eng.Camera.Offset = engine.Vector2{X: float64(r.w) / 2, Y: float64(r.h) / 2}

			// Recompute zoom for the new resolution right away: while the menu is
			// open the (paused) CameraRig isn't running to do it, so a stale zoom
			// could otherwise peek past the walls behind the overlay.
			eng.Camera.Zoom = deriveZoom(float64(r.w), float64(r.h), userZoom)
		}
	}

	ebiten.SetWindowSize(r.w, r.h)
}

// Settings-page row indices.
const (
	settingControls = iota
	settingFullscreen
	settingResolution
	settingLanguage
	settingBack
)

// SettingsMenu is the settings + key-rebinding screen shared by the in-game
// pause menu and the main menu. It edits process-global state (resolution,
// fullscreen, language, key bindings). eng is the running engine when opened
// in-game (to recenter its camera on a resolution change) or nil from the main
// menu, which has no camera. Driven directly (Update/Draw) by whichever menu
// opens it -- it is not a tree node.
type SettingsMenu struct {
	eng      *engine.Engine
	onBack   func() // leave the screen (return to whatever opened it)
	controls bool   // showing the controls sub-page vs the settings page

	selected  int
	rebinding string // action currently capturing a key, "" if none
}

func NewSettingsMenu(eng *engine.Engine, onBack func()) *SettingsMenu {
	return &SettingsMenu{eng: eng, onBack: onBack}
}

func (s *SettingsMenu) Update() {
	// While capturing a key, do nothing else: the next key pressed becomes the
	// new binding (Esc cancels).
	if s.rebinding != "" {
		s.captureKey()

		return
	}

	if s.controls {
		if engine.IsActionJustPressed("pause") {
			s.setControls(false)

			return
		}

		s.selected = menuNavigate(s.selected, len(rebindable)+1) // +1 for "Back"

		if engine.IsActionJustPressed("ui_accept") {
			s.activateControls()
		}

		return
	}

	if engine.IsActionJustPressed("pause") {
		s.onBack()

		return
	}

	s.selected = menuNavigate(s.selected, settingBack+1)

	if engine.IsActionJustPressed("ui_accept") {
		s.activateSettings()
	}
}

// Draw renders the settings rows only; the caller owns the background (a dim
// overlay over the paused scene in-game, a solid colour in the main menu).
func (s *SettingsMenu) Draw(screen *ebiten.Image) {
	w := float64(screen.Bounds().Dx())
	h := float64(screen.Bounds().Dy())

	scale := core.UIScale(h)
	x := w/2 - 90*scale
	y := h/2 - 48*scale

	if s.controls {
		engine.DrawText(
			screen,
			i18n.T("controls.title"),
			engine.TextOptions{X: x, Y: y - menuLineH*scale},
		)

		for i, rb := range rebindable {
			value := keyName(rb.action)
			if s.rebinding == rb.action {
				value = i18n.T("controls.press_key")
			}

			drawMenuRow(screen, x, y, i, s.selected, i18n.T(rb.labelKey)+":  "+value, scale)
		}

		drawMenuRow(screen, x, y, len(rebindable), s.selected, i18n.T("menu.back"), scale)

		return
	}

	engine.DrawText(
		screen,
		i18n.T("settings.title"),
		engine.TextOptions{X: x, Y: y - menuLineH*scale},
	)

	res := resolutions[resolutionIndex]

	drawMenuRow(screen, x, y, settingControls, s.selected, i18n.T("settings.controls"), scale)
	drawMenuRow(
		screen, x, y, settingFullscreen, s.selected,
		i18n.Tf("settings.fullscreen", onOff(ebiten.IsFullscreen())), scale,
	)
	drawMenuRow(
		screen,
		x,
		y,
		settingResolution,
		s.selected,
		i18n.Tf("settings.resolution", res.w, res.h),
		scale,
	)
	drawMenuRow(
		screen,
		x,
		y,
		settingLanguage,
		s.selected,
		i18n.Tf("settings.language", i18n.T("lang.name")),
		scale,
	)
	drawMenuRow(screen, x, y, settingBack, s.selected, i18n.T("menu.back"), scale)
}

func (s *SettingsMenu) activateSettings() {
	switch s.selected {
	case settingControls:
		s.setControls(true)
	case settingFullscreen:
		ebiten.SetFullscreen(!ebiten.IsFullscreen())
	case settingResolution:
		resolutionIndex = (resolutionIndex + 1) % len(resolutions)

		ApplyResolution(s.eng)
	case settingLanguage:
		i18n.SetLang(i18n.NextLang())
	case settingBack:
		s.onBack()
	}
}

// activateControls handles the controls page: pick an action to rebind, or Back.
func (s *SettingsMenu) activateControls() {
	if s.selected < len(rebindable) {
		s.rebinding = rebindable[s.selected].action // start capturing a key

		return
	}

	s.setControls(false) // "Back"
}

// setControls switches between the settings page and the controls sub-page,
// resetting the cursor.
func (s *SettingsMenu) setControls(on bool) {
	s.controls = on
	s.selected = 0
}

// captureKey waits for the next key press and binds it to the action being
// rebound, replacing its previous keys. Esc cancels without changing anything.
func (s *SettingsMenu) captureKey() {
	if engine.IsActionJustPressed("pause") {
		s.rebinding = ""

		return
	}

	keys := inpututil.AppendJustPressedKeys(nil)
	if len(keys) == 0 {
		return
	}

	engine.Set(s.rebinding, engine.Binding{Keys: []ebiten.Key{keys[0]}})
	s.rebinding = ""
}

func onOff(b bool) string {
	if b {
		return i18n.T("settings.on")
	}

	return i18n.T("settings.off")
}

// keyName is the display name of the first key bound to action ("—" if none).
func keyName(action string) string {
	b := engine.Bound(action)
	if len(b.Keys) == 0 {
		return i18n.T("controls.unbound")
	}

	return b.Keys[0].String()
}

// menuNavigate returns the new cursor index after this frame's up/down input,
// wrapping around count. Shared by every keyboard menu in this package.
func menuNavigate(selected, count int) int {
	switch {
	case engine.IsActionJustPressed("menu_up"):
		return (selected - 1 + count) % count
	case engine.IsActionJustPressed("menu_down"):
		return (selected + 1) % count
	}

	return selected
}

// drawMenuRow renders one selectable menu row, highlighting it when it's the
// cursor position. Shared by the pause menu and the settings screen.
func drawMenuRow(screen *ebiten.Image, x, y float64, i, selected int, text string, scale float64) {
	clr := color.Color(color.RGBA{R: 190, G: 190, B: 190, A: 255})
	prefix := "   "

	if i == selected {
		clr = color.White
		prefix = " > "
	}

	engine.DrawText(screen, prefix+text, engine.TextOptions{
		X: x, Y: y + float64(i)*menuLineH*scale, Color: clr,
	})
}
