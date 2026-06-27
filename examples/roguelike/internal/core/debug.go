package core

import (
	"fmt"

	"osen/engine"
)

// DebugLabel is this game's debug-overlay label: the engine default plus the
// network identity every node carries here -- its NetworkID, its parent's, and a
// one-shot tag. Installed once via engine.DebugLabel so it applies to every node
// without the engine knowing about our OneShot marker. (Whether the overlay is
// even drawn is the engine's call; this only formats the line.)
func DebugLabel(n engine.Node) string {
	var parent engine.NodeID
	if p := n.Parent(); p != nil {
		parent = p.NetworkID()
	}

	label := fmt.Sprintf("%s netID:%d parID:%d", engine.DefaultDebugLabel(n), n.NetworkID(), parent)

	if _, ok := n.(OneShot); ok {
		label += " one-shot"
	}

	return label
}
