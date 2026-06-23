package engine

import (
	"sort"

	"github.com/hajimehoshi/ebiten/v2"
)

// UpdateTree runs the game-logic pass: Ready once, then Update, then recurse,
// then sweep QueueFree'd children. It deliberately does NOT touch globalCache;
// that is refreshTransforms' job, run by Engine after the whole tree updates.
// The split is what removes one-frame lag when a node moves itself in Update --
// see Engine.Simulate for the full pass order. Implemented once, never overridden.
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

// refreshTransforms walks top-down and recomputes every globalCache from the
// now-final local transforms, so collision, picking, and draw see this frame's
// positions. It is a free function, not a Node method: propagation is identical
// for every node and has no overridable hook.
func refreshTransforms(n Node, parentGlobal Transform) {
	b := n.base()
	b.globalCache = parentGlobal.Combine(b.transform)

	for _, c := range b.children {
		refreshTransforms(c, b.globalCache)
	}
}

// walk visits n and every descendant top-down (parent before children) -- the
// shared primitive behind the system tree-scans (collidables, physics bodies).
// refreshTransforms and exitSubtree don't use it (one threads parent state down,
// the other runs bottom-up); walkTopToBottom is the abortable reverse-z variant.
func walk(n Node, fn func(Node)) {
	fn(n)

	for _, c := range n.Children() {
		walk(c, fn)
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
// it's being ranged over. A freed child takes its whole subtree with it, so
// exitSubtree fires ExitTree across all of it (see there). It then flushes any
// QueueAddChild'd children: attaching after the free sweep keeps a fresh child
// from being mistaken for a freed one, and after the update loop so it enters
// the tree cleanly (Ready next frame).
func (b *BaseNode) removeFreedChildren() {
	write := 0

	for _, c := range b.children {
		if c.IsQueuedForFree() {
			exitSubtree(c)

			continue
		}

		b.children[write] = c
		write++
	}

	b.children = b.children[:write]

	for _, c := range b.pendingChildren {
		b.AddChild(c)
	}

	b.pendingChildren = b.pendingChildren[:0]
}

// exitSubtree fires ExitTree across n's whole subtree -- children before their
// parent (bottom-up, like Godot's NOTIFICATION_EXIT_TREE) -- and detaches every
// node. Freeing a node frees its descendants too, so they get the same teardown
// (e.g. an AudioPlayer nested under a freed scene stops sounding), not just the
// node that was QueueFree'd.
func exitSubtree(n Node) {
	for _, c := range n.base().children {
		exitSubtree(c)
	}

	n.ExitTree()
	n.setParent(nil)
}
