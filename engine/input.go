package engine

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Binding is the set of physical inputs that trigger one action. Any of them
// firing counts (logical OR), so "jump = Space | W | gamepad A" is one Binding
// with two Keys and one Button. Gamepad buttons use the standard layout, so
// "A" means the same face button on any standard controller.
type Binding struct {
	Keys    []ebiten.Key
	Buttons []ebiten.StandardGamepadButton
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
	cur.Buttons = append(cur.Buttons, b.Buttons...)
	m.actions[action] = cur
}

// IsActionPressed reports whether any input bound to action is held this frame.
func (m *InputMap) IsActionPressed(action string) bool {
	b := m.actions[action]
	for _, k := range b.Keys {
		if ebiten.IsKeyPressed(k) {
			return true
		}
	}

	return anyGamepad(b.Buttons, ebiten.IsStandardGamepadButtonPressed)
}

// IsActionJustPressed reports whether any input bound to action went down this
// frame (edge), the equivalent of inpututil.IsKeyJustPressed for an action.
func (m *InputMap) IsActionJustPressed(action string) bool {
	b := m.actions[action]
	for _, k := range b.Keys {
		if inpututil.IsKeyJustPressed(k) {
			return true
		}
	}

	return anyGamepad(b.Buttons, inpututil.IsStandardGamepadButtonJustPressed)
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

func Bind(action string, b Binding)          { DefaultInput.Bind(action, b) }
func IsActionPressed(action string) bool     { return DefaultInput.IsActionPressed(action) }
func IsActionJustPressed(action string) bool { return DefaultInput.IsActionJustPressed(action) }
