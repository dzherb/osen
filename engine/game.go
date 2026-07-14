package engine

import (
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

// Engine ties the node tree, collision world, picking and (optional)
// network interpolation together behind ebiten.Game, so a concrete game
// only has to build a scene tree and call Run.
type Engine struct {
	Scenes    *SceneManager
	Collision *CollisionWorld
	Picking   *PickingSystem
	// Physics is nil by default (no gravity, no push-out — plenty of games
	// only need overlap detection from Collision). Assign a *PhysicsWorld
	// before Run to integrate and resolve Bodies; see physics.go.
	Physics *PhysicsWorld
	// Network is nil by default (single-player / no networking). Assign a
	// *NetworkInterpolator before Run to enable client-side interpolation
	// for Synchronizable nodes with AuthorityRemote.
	Network *NetworkInterpolator

	// Camera is nil by default (world == screen). Assign a *Camera to render
	// the tree through a view transform (follow/zoom/rotate); see camera.go.
	// Mutate it from your own Update to move the view.
	Camera *Camera

	// Paused freezes the current scene's update loop while leaving Persistent
	// untouched. Attach pause menus, audio managers, or any overlay to
	// Persistent — they stay live; gameplay nodes in the current scene stop.
	//
	// ponytail: no PersistentPaused — Persistent is for always-on managers;
	// a global freeze belongs in a dedicated scene (Goto). Add if a real case appears.
	Paused bool

	// Debug draws an overlay each frame: an FPS/TPS readout plus a label over
	// every node (its DebugInfo() if it implements DebugInfoer, else Name+ID).
	// Off by default; flip it from your own Update, e.g. on an InputMap action:
	//
	//	if engine.IsActionJustPressed("debug") { e.Debug = !e.Debug }
	Debug bool

	// DebugShapes draws every Collidable's outline each frame (see
	// DebugShapeColorer). Off by default; toggle it like Debug.
	DebugShapes bool

	ScreenWidth, ScreenHeight int

	startTime time.Time
}

func NewEngine(width, height int) *Engine {
	return &Engine{
		Scenes:       NewSceneManager(),
		Collision:    NewCollisionWorld(),
		Picking:      NewPickingSystem(),
		ScreenWidth:  width,
		ScreenHeight: height,
		startTime:    time.Now(),
	}
}

// Simulate advances the scene graph by dt with no ebiten dependency, so the
// exact same node tree can run headless on an authoritative server (its own
// ticker, no window) and inside the client's ebiten loop. It does the engine's
// three game-logic passes; the client layers cursor picking and network
// interpolation on top in Update, neither of which a server needs.
func (e *Engine) Simulate(dt float64) {
	// Pass 1: game logic.
	// Persistent always runs so menus and global managers stay live on pause.
	// The current scene is skipped when Paused.
	e.Scenes.Persistent.UpdateTree(dt)

	if !e.Paused {
		if c := e.Scenes.Current(); c != nil {
			c.UpdateTree(dt)
		}
	}
	// Sweep QueueFree'd children of Root (e.g. the old scene after Goto)
	// even while paused, so scene transitions work regardless of pause state.
	e.Scenes.Root.base().removeFreedChildren()

	// Integrate gravity/velocity before the transform sweep so moved Bodies
	// propagate this frame (same reason game logic settles before pass 2).
	// Physics is opt-in: nil unless the game assigned a PhysicsWorld.
	if e.Physics != nil && !e.Paused {
		e.Physics.Integrate(e.Scenes.Root, dt)
	}

	// Pass 2: propagate transforms top-down now that all positions are set.
	// Collision, Picking, and Draw all read globalCache, so they must come
	// after this, never before.
	refreshTransforms(e.Scenes.Root, NewTransform())

	// Pass 3: systems that need this-frame world positions.
	e.Collision.Step(e.Scenes.Root)

	// Push solid Bodies apart, then re-settle transforms so Draw and the next
	// frame's logic read resolved positions.
	if e.Physics != nil && !e.Paused && e.Physics.Resolve(e.Scenes.Root) {
		refreshTransforms(e.Scenes.Root, NewTransform())
	}
}

func (e *Engine) Update() error {
	e.Simulate(1.0 / float64(ebiten.TPS()))

	cx, cy := ebiten.CursorPosition()
	cursor := Vector2{X: float64(cx), Y: float64(cy)}
	// Picking tests against the world-space globalCache, so a camera's view
	// must be undone on the cursor first (screen -> world).
	if e.Camera != nil {
		cursor = e.Camera.ScreenToWorld(cursor)
	}

	mouseDown := ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	e.Picking.Update(e.Scenes.Root, cursor, mouseDown)

	if e.Network != nil {
		e.Network.Step(e.Now())
	}

	return nil
}

func (e *Engine) Draw(screen *ebiten.Image) {
	if e.Camera == nil {
		e.Scenes.Root.DrawTree(screen)

		if e.Debug {
			e.drawDebug(screen)
		}

		if e.DebugShapes {
			e.drawDebugShapes(screen)
		}

		return
	}

	// Re-seed the transform sweep with the camera's view so the whole tree
	// draws in screen space (every node already reads GlobalTransform), then
	// restore the world-space cache so the next frame's logic, collision, and
	// picking keep seeing world coordinates. Recomputed from local transforms,
	// so it stays correct even if ebiten calls Draw more than once per Update.
	//
	// ponytail: two extra O(n) sweeps, and only when a camera is set; add a
	// dirty flag / separate draw-cache if a huge tree ever shows up in a profile.
	refreshTransforms(e.Scenes.Root, e.Camera.View())
	e.Scenes.Root.DrawTree(screen)

	// Overlay draws here, while globalCache is still screen space (node labels
	// land where the nodes drew), then the world cache is restored for logic.
	if e.Debug {
		e.drawDebug(screen)
	}

	if e.DebugShapes {
		e.drawDebugShapes(screen)
	}

	refreshTransforms(e.Scenes.Root, NewTransform())
}

func (e *Engine) Layout(outsideWidth, outsideHeight int) (int, int) {
	return e.ScreenWidth, e.ScreenHeight
}

// Run starts the ebiten game loop with this Engine as the ebiten.Game.
func (e *Engine) Run(title string) error {
	ebiten.SetWindowSize(e.ScreenWidth, e.ScreenHeight)
	ebiten.SetWindowTitle(title)

	return ebiten.RunGame(e)
}

// Now returns elapsed seconds since the engine was created. Use it as the
// timestamp when feeding snapshots into NetworkInterpolator.Receive, so Receive
// and the internal Network.Step share one time origin.
func (e *Engine) Now() float64 { return time.Since(e.startTime).Seconds() }
