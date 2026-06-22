package engine

import (
	"sort"

	"github.com/hajimehoshi/ebiten/v2"
)

// UpdateTree runs the game-logic pass: Ready once, then Update, then recurse
// into children, then sweep QueueFree'd nodes.
//
// Deliberately does NOT touch globalCache -- that is a separate concern
// handled by refreshTransforms, which Engine calls after UpdateTree finishes
// the whole tree. This two-pass split is what eliminates the one-frame lag
// during drag (and anywhere else a node mutates its own Transform in Update):
//
//	Engine.Update:
//	  1. UpdateTree    -- all Updates run, local transforms are final
//	  2. refreshTransforms -- one top-down sweep, globalCaches become fresh
//	  3. Collision / Picking -- operate on this-frame world positions
//
//	Engine.Draw:
//	  4. DrawTree      -- draws using the fresh globalCaches from step 2
//
// This is implemented once here and never overridden -- concrete node types
// only ever touch Update/Draw/Ready/ExitTree.
func (b *BaseNode) UpdateTree(dt float64) {
	if !b.readyCalled {
		b.readyCalled = true
		b.self.Ready()
	}

	b.self.Update(dt)

	b.ensureSorted()

	for _, c := range b.children {
		c.UpdateTree(dt)
	}

	b.removeFreedChildren()
}

// refreshTransforms is called by Engine after UpdateTree finishes the whole
// tree. It walks top-down and recomputes every globalCache from the now-final
// local transforms, so collision, picking, and draw all see positions from
// this frame rather than last frame.
//
// It is a free function (not a method on Node) because transform propagation
// has no overridable hook: every node propagates the same way, and concrete
// types never need to intercept it.
func refreshTransforms(n Node, parentGlobal Transform) {
	b := n.base()
	b.globalCache = parentGlobal.Combine(b.transform)

	for _, c := range b.children {
		refreshTransforms(c, b.globalCache)
	}
}

// DrawTree relies on globalCaches having been refreshed by refreshTransforms
// earlier in the same frame (guaranteed by Engine's Update/Draw ordering).
// It does not recompute transforms itself.
func (b *BaseNode) DrawTree(screen *ebiten.Image) {
	b.ensureSorted()
	b.self.Draw(screen)

	for _, c := range b.children {
		c.DrawTree(screen)
	}
}

func (b *BaseNode) ensureSorted() {
	if !b.zDirty {
		return
	}

	sort.SliceStable(b.children, func(i, j int) bool {
		return b.children[i].ZIndex() < b.children[j].ZIndex()
	})
	b.zDirty = false
}

// removeFreedChildren sweeps QueueFree'd children once per frame, after the
// whole subtree has already been updated -- never mutates b.children while
// it's being ranged over.
func (b *BaseNode) removeFreedChildren() {
	write := 0

	for _, c := range b.children {
		if c.IsQueuedForFree() {
			c.ExitTree()
			c.setParent(nil)

			continue
		}

		b.children[write] = c
		write++
	}

	b.children = b.children[:write]
}
