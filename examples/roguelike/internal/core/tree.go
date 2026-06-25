package core

import "osen/engine"

// Root walks up to the top of the tree (the SceneManager Root).
func Root(n engine.Node) engine.Node {
	for n.Parent() != nil {
		n = n.Parent()
	}

	return n
}

// Collect gathers every node of type T in the subtree rooted at root for which
// keep returns true (pass a nil keep to take all). It replaces the per-type
// collectPlayers/collectEnemies walkers: the entity packages call
// Collect[*player.Player](root, alive) etc. O(n) over the tree.
func Collect[T engine.Node](root engine.Node, keep func(T) bool) []T {
	var out []T

	var walk func(engine.Node)

	walk = func(n engine.Node) {
		if t, ok := n.(T); ok && (keep == nil || keep(t)) {
			out = append(out, t)
		}

		for _, c := range n.Children() {
			walk(c)
		}
	}

	walk(root)

	return out
}
