package engine

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/stretchr/testify/assert"
)

// Bind accumulates rather than replaces, so a keyboard bind and a later gamepad
// bind for the same action both stick. Unbound (and bound-but-idle) actions
// read false without a running game -- no ebiten input loop touched here.
func TestInputMapBindMerges(t *testing.T) {
	t.Parallel()

	m := NewInputMap()
	m.Bind("jump", Binding{Keys: []ebiten.Key{ebiten.KeySpace}})
	m.Bind("jump", Binding{
		Keys:         []ebiten.Key{ebiten.KeyW},
		MouseButtons: []ebiten.MouseButton{ebiten.MouseButtonLeft},
		Buttons:      []ebiten.StandardGamepadButton{ebiten.StandardGamepadButtonRightBottom},
	})

	b := m.actions["jump"]
	assert.Equal(t, []ebiten.Key{ebiten.KeySpace, ebiten.KeyW}, b.Keys)
	assert.Equal(t, []ebiten.MouseButton{ebiten.MouseButtonLeft}, b.MouseButtons)
	assert.Len(t, b.Buttons, 1)

	assert.False(t, m.IsActionPressed("nope"))
	assert.False(t, m.IsActionJustPressed("nope"))
	assert.False(t, m.IsActionJustReleased("nope"))
}
