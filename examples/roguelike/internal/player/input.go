package player

import (
	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// keyboardInput is the default controller: read the keyboard, no sequence (only
// the networked client stamps sequences for reconciliation).
func keyboardInput() (engine.Vector2, bool, uint64) {
	if core.IsInputCaptured() { // chat/console open: no movement, no attack
		return engine.Vector2{}, false, 0
	}

	return inputDir(), engine.IsActionJustPressed("attack"), 0
}

// inputDir reads the four movement actions into a normalized direction.
func inputDir() engine.Vector2 {
	dx, dy := MoveAxes()

	return core.Normalize(engine.Vector2{X: dx, Y: dy})
}

// MoveAxes reads the raw -1/0/+1 movement intent (the predictor normalizes it).
// Exported for the co-op client, which sends the raw axes to the server.
func MoveAxes() (dx, dy float64) {
	if engine.IsActionPressed("move_left") {
		dx--
	}

	if engine.IsActionPressed("move_right") {
		dx++
	}

	if engine.IsActionPressed("move_up") {
		dy--
	}

	if engine.IsActionPressed("move_down") {
		dy++
	}

	return dx, dy
}
