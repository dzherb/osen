package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// trackNode records lifecycle calls for testing tree traversal.
type trackNode struct {
	BaseNode
	readyCalls  int
	updateCalls int
	exitCalls   int
}

func newTrackNode() *trackNode      { return InitNode(&trackNode{}) }
func (n *trackNode) Ready()         { n.readyCalls++ }
func (n *trackNode) Update(float64) { n.updateCalls++ }
func (n *trackNode) ExitTree()      { n.exitCalls++ }

// --- Identity ---

func TestInitNodeAssignsUniqueIDs(t *testing.T) {
	t.Parallel()

	a, b := NewGroup(), NewGroup()
	assert.NotEqual(t, a.ID(), b.ID())
}

func TestInitNodeIdentityTransform(t *testing.T) {
	t.Parallel()

	g := NewGroup()
	tr := g.Transform()
	assert.Equal(t, Vector2{1, 1}, tr.Scale)
	assert.Equal(t, Vector2{0, 0}, tr.Position)
	assert.Equal(t, 0.0, tr.Rotation)
}

// --- Tree links ---

func TestAddChildSetsParent(t *testing.T) {
	t.Parallel()

	parent, child := NewGroup(), NewGroup()
	parent.AddChild(child)
	assert.Equal(t, parent, child.Parent())
	require.Len(t, parent.Children(), 1)
	assert.Equal(t, child, parent.Children()[0])
}

func TestRemoveChildClearsParent(t *testing.T) {
	t.Parallel()

	parent, child := NewGroup(), NewGroup()
	parent.AddChild(child)
	parent.RemoveChild(child)
	assert.Nil(t, child.Parent())
	assert.Empty(t, parent.Children())
}

func TestQueueFree(t *testing.T) {
	t.Parallel()

	g := NewGroup()
	assert.False(t, g.IsQueuedForFree())
	g.QueueFree()
	assert.True(t, g.IsQueuedForFree())
}

func TestQueueAddChildDeferredUntilSweep(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	child := NewGroup()
	root.QueueAddChild(child)
	assert.Empty(t, root.Children()) // not attached yet

	root.UpdateTree(0) // the pass runs, then the sweep flushes pending adds
	require.Len(t, root.Children(), 1)
	assert.Equal(t, child, root.Children()[0])
	assert.Equal(t, root, child.Parent())
}

// deferSpawner queues a child from its own Update, the case QueueAddChild exists
// for (mutating a live children slice mid-traversal is fragile).
type deferSpawner struct {
	BaseNode
	child *trackNode
}

func (d *deferSpawner) Update(float64) {
	if d.child == nil {
		d.child = newTrackNode()
		d.QueueAddChild(d.child)
	}
}

func TestQueueAddChildFromUpdateReadyNextFrame(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	s := InitNode(&deferSpawner{})
	root.AddChild(s)

	root.UpdateTree(0) // Update queues the child; the sweep attaches it
	require.Len(t, s.Children(), 1)
	// Deferred: the child does not run during the pass it was added in.
	assert.Equal(t, 0, s.child.readyCalls)
	assert.Equal(t, 0, s.child.updateCalls)

	root.UpdateTree(0) // now it participates
	assert.Equal(t, 1, s.child.readyCalls)
	assert.Equal(t, 1, s.child.updateCalls)
}

// --- Tree traversal ---

func TestReadyCalledExactlyOnce(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	n := newTrackNode()
	root.AddChild(n)
	root.UpdateTree(0)
	root.UpdateTree(0)
	assert.Equal(t, 1, n.readyCalls)
	assert.Equal(t, 2, n.updateCalls)
}

func TestQueueFreeRemovedAndExitTreeCalled(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	child := newTrackNode()
	root.AddChild(child)
	root.UpdateTree(0)
	child.QueueFree()
	root.UpdateTree(0)
	assert.Empty(t, root.Children())
	assert.Equal(t, 1, child.exitCalls)
}

// exitOrderNode appends its tag on ExitTree, to check the cascade order.
type exitOrderNode struct {
	BaseNode
	tag string
	log *[]string
}

func (n *exitOrderNode) ExitTree() { *n.log = append(*n.log, n.tag) }

func TestExitTreeCascadesBottomUp(t *testing.T) {
	t.Parallel()

	var log []string

	mk := func(tag string) *exitOrderNode {
		return InitNode(&exitOrderNode{tag: tag, log: &log})
	}

	root := NewGroup()
	parent, child, grand := mk("parent"), mk("child"), mk("grand")
	child.AddChild(grand)
	parent.AddChild(child)
	root.AddChild(parent)

	parent.QueueFree()
	root.UpdateTree(0) // sweeps root's freed children

	// Freeing parent tears down its whole subtree, children before parents.
	assert.Equal(t, []string{"grand", "child", "parent"}, log)
	assert.Empty(t, root.Children())
}

func TestZIndexSortedOnUpdate(t *testing.T) {
	t.Parallel()

	parent := NewGroup()
	c1, c2 := NewGroup(), NewGroup()
	c1.SetZIndex(5)
	c2.SetZIndex(1)
	parent.AddChild(c1)
	parent.AddChild(c2)
	parent.UpdateTree(0)
	children := parent.Children()
	require.Len(t, children, 2)
	assert.Equal(t, 1, children[0].ZIndex())
	assert.Equal(t, 5, children[1].ZIndex())
}

func TestRefreshTransformsPropagates(t *testing.T) {
	t.Parallel()

	root := NewGroup()
	child := NewGroup()
	root.Transform().Position = Vector2{10, 0}
	child.Transform().Position = Vector2{5, 0}
	root.AddChild(child)
	refreshTransforms(root, NewTransform())
	assert.Equal(t, Vector2{15, 0}, child.GlobalTransform().Position)
}

// --- SceneManager ---

func TestSceneManagerGoto(t *testing.T) {
	t.Parallel()

	sm := NewSceneManager()
	s := NewScene()
	sm.Goto(s)
	assert.Equal(t, s, sm.Current())

	found := false

	for _, c := range sm.Root.Children() {
		if c.ID() == s.ID() {
			found = true
		}
	}

	assert.True(t, found, "current scene should be a child of Root")
}

func TestSceneManagerPreviousQueuedFree(t *testing.T) {
	t.Parallel()

	sm := NewSceneManager()
	first := NewScene()
	sm.Goto(first)
	sm.Goto(NewScene())
	assert.True(t, first.IsQueuedForFree())
}

func TestSceneManagerPersistentSurvivesGoto(t *testing.T) {
	t.Parallel()

	sm := NewSceneManager()
	marker := NewGroup()
	sm.Persistent.AddChild(marker)

	sm.Goto(NewScene())
	sm.Goto(NewScene())

	found := false

	for _, c := range sm.Persistent.Children() {
		if c.ID() == marker.ID() {
			found = true
		}
	}

	assert.True(t, found, "Persistent children survive scene transitions")
}
