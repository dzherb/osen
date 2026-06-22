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

func (e *Engine) Update() error {
	dt := 1.0 / float64(ebiten.TPS())

	// Pass 1: game logic -- all Updates run, local transforms become final.
	e.Scenes.Root.UpdateTree(dt)

	// Pass 2: propagate transforms top-down now that all positions are set.
	// Collision, Picking, and Draw all read globalCache, so they must come
	// after this, never before.
	refreshTransforms(e.Scenes.Root, NewTransform())

	// Pass 3: systems that need this-frame world positions.
	e.Collision.Step(e.Scenes.Root)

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

func (e *Engine) now() float64 {
	return time.Since(e.startTime).Seconds()
}
