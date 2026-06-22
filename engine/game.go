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
	// Network is nil by default (single-player / no networking). Assign a
	// *NetworkInterpolator before Run to enable client-side interpolation
	// for Synchronizable nodes with AuthorityRemote.
	Network *NetworkInterpolator

	// Paused freezes the current scene's update loop while leaving Persistent
	// untouched. Attach pause menus, audio managers, or any overlay to
	// Persistent — they stay live; gameplay nodes in the current scene stop.
	//
	// ponytail: no PersistentPaused — Persistent is for always-on managers;
	// a global freeze belongs in a dedicated scene (Goto). Add if a real case appears.
	Paused bool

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

	// Pass 2: propagate transforms top-down now that all positions are set.
	// Collision, Picking, and Draw all read globalCache, so they must come
	// after this, never before.
	refreshTransforms(e.Scenes.Root, NewTransform())

	// Pass 3: systems that need this-frame world positions.
	e.Collision.Step(e.Scenes.Root)
}

func (e *Engine) Update() error {
	e.Simulate(1.0 / float64(ebiten.TPS()))

	cx, cy := ebiten.CursorPosition()
	mouseDown := ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	e.Picking.Update(e.Scenes.Root, Vector2{X: float64(cx), Y: float64(cy)}, mouseDown)

	if e.Network != nil {
		e.Network.Step(e.now())
	}

	return nil
}

func (e *Engine) Draw(screen *ebiten.Image) {
	e.Scenes.Root.DrawTree(screen)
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

// Now returns elapsed seconds since the engine was created.
// Use this as the timestamp when feeding snapshots into NetworkInterpolator.Receive
// so that Receive and the internal Network.Step share the same time origin.
func (e *Engine) Now() float64 { return e.now() }

func (e *Engine) now() float64 {
	return time.Since(e.startTime).Seconds()
}
