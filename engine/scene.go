package engine

// Scene is just a Group by convention -- a level is a node whose children
// change on scene swap, nothing more special than that.
type Scene struct {
	BaseNode
}

func NewScene() *Scene {
	return InitNode(&Scene{})
}

// SceneManager owns a fixed Root, a Persistent bucket that survives scene
// changes untouched (input manager, audio bus, global UI -- attach those as
// children of Persistent, never of the current Scene), and tracks which
// Scene is currently attached.
type SceneManager struct {
	Root       *Group
	Persistent *Group
	current    Node
}

func NewSceneManager() *SceneManager {
	root := NewGroup()
	root.SetName("Root")

	persistent := NewGroup()
	persistent.SetName("Persistent")

	root.AddChild(persistent)

	return &SceneManager{Root: root, Persistent: persistent}
}

// Goto queues the current scene for removal (it finishes this frame, then
// is detached -- standard QueueFree semantics) and attaches the new one
// immediately. Nodes under Persistent are never touched.
func (sm *SceneManager) Goto(scene Node) {
	if sm.current != nil {
		sm.current.QueueFree()
	}

	sm.Root.AddChild(scene)
	sm.current = scene
}

func (sm *SceneManager) Current() Node { return sm.current }
