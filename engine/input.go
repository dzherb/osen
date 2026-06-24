package engine

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Binding is the set of physical inputs that trigger one action. Any of them
// firing counts (logical OR), so "jump = Space | W | LMB | gamepad A" is one
// Binding with its Keys, MouseButtons, and Buttons. Gamepad buttons use the
// standard layout, so "A" means the same face button on any standard controller.
type Binding struct {
	Keys         []ebiten.Key
	MouseButtons []ebiten.MouseButton
	Buttons      []ebiten.StandardGamepadButton
}

// InputMap maps action names to physical inputs, so game code asks for an
// action ("jump") instead of a device key -- rebind, or add a gamepad, without
// touching gameplay. Mirrors Godot's InputMap; for the common single-player
// case use the package-level Bind/IsActionPressed backed by DefaultInput.
type InputMap struct {
	actions map[string]Binding
}

func NewInputMap() *InputMap {
	return &InputMap{actions: map[string]Binding{}}
}

// Bind adds inputs to an action, merging with anything already bound -- so
// repeated calls accumulate (keyboard now, gamepad later) rather than replace.
func (m *InputMap) Bind(action string, b Binding) {
	cur := m.actions[action]
	cur.Keys = append(cur.Keys, b.Keys...)
	cur.MouseButtons = append(cur.MouseButtons, b.MouseButtons...)
	cur.Buttons = append(cur.Buttons, b.Buttons...)
	m.actions[action] = cur
}

// Set replaces every input bound to action (unlike Bind, which merges) -- the
// path a rebind/settings screen needs to overwrite a key.
func (m *InputMap) Set(action string, b Binding) { m.actions[action] = b }

// Bound returns the inputs currently bound to action (a zero Binding if none),
// so a settings UI can show what a key is mapped to.
func (m *InputMap) Bound(action string) Binding { return m.actions[action] }

// IsActionPressed reports whether any input bound to action is held this frame.
func (m *InputMap) IsActionPressed(action string) bool {
	return m.match(action,
		ebiten.IsKeyPressed, ebiten.IsMouseButtonPressed, ebiten.IsStandardGamepadButtonPressed)
}

// IsActionJustPressed reports whether any input bound to action went down this
// frame (edge), the equivalent of inpututil.IsKeyJustPressed for an action.
func (m *InputMap) IsActionJustPressed(action string) bool {
	return m.match(action,
		inpututil.IsKeyJustPressed, inpututil.IsMouseButtonJustPressed,
		inpututil.IsStandardGamepadButtonJustPressed)
}

// IsActionJustReleased reports whether any input bound to action came up this
// frame (edge) -- the release counterpart to IsActionJustPressed.
func (m *InputMap) IsActionJustReleased(action string) bool {
	return m.match(action,
		inpututil.IsKeyJustReleased, inpututil.IsMouseButtonJustReleased,
		inpututil.IsStandardGamepadButtonJustReleased)
}

// match reports whether any input bound to action satisfies the per-device
// predicates -- one place for the key/mouse/gamepad fan-out so the three edge
// variants above only differ by which ebiten/inpututil funcs they pass.
func (m *InputMap) match(
	action string,
	key func(ebiten.Key) bool,
	mouse func(ebiten.MouseButton) bool,
	gamepad func(ebiten.GamepadID, ebiten.StandardGamepadButton) bool,
) bool {
	b := m.actions[action]
	for _, k := range b.Keys {
		if key(k) {
			return true
		}
	}

	for _, mb := range b.MouseButtons {
		if mouse(mb) {
			return true
		}
	}

	return anyGamepad(b.Buttons, gamepad)
}

// anyGamepad reports whether pressed() is true for any bound button on any
// connected standard-layout gamepad. Non-standard pads are skipped: the
// standard-button funcs are only meaningful under the standard layout.
func anyGamepad(
	buttons []ebiten.StandardGamepadButton,
	pressed func(ebiten.GamepadID, ebiten.StandardGamepadButton) bool,
) bool {
	if len(buttons) == 0 {
		return false
	}

	for _, id := range ebiten.AppendGamepadIDs(nil) {
		if !ebiten.IsStandardGamepadLayoutAvailable(id) {
			continue
		}

		for _, btn := range buttons {
			if pressed(id, btn) {
				return true
			}
		}
	}

	return false
}

// DefaultInput backs the package-level helpers below -- the Godot-style global
// Input singleton. Games needing separate maps (local co-op) make their own
// with NewInputMap.
var DefaultInput = NewInputMap() //nolint:gochecknoglobals

func Bind(action string, b Binding)      { DefaultInput.Bind(action, b) }
func Set(action string, b Binding)       { DefaultInput.Set(action, b) }
func Bound(action string) Binding        { return DefaultInput.Bound(action) }
func IsActionPressed(action string) bool { return DefaultInput.IsActionPressed(action) }

func IsActionJustPressed(action string) bool  { return DefaultInput.IsActionJustPressed(action) }
func IsActionJustReleased(action string) bool { return DefaultInput.IsActionJustReleased(action) }
