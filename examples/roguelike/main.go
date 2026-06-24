// Command roguelike is a co-op melee dungeon crawler built on the osen engine
// (Binding-of-Isaac-like). Phase 1: a single arena, melee combat, chasing
// enemies. Single-player for now -- the entities are written as authoritative
// sim nodes so networking layers on later without rewriting gameplay.
package main

import (
	"log"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/game"
)

func main() {
	eng := engine.NewEngine(game.ViewW, game.ViewH)
	// Top-down: physics for velocity integration + wall push-out, zero gravity.
	eng.Physics = &engine.PhysicsWorld{}
	eng.Camera = engine.NewCamera(game.ViewW, game.ViewH)

	engine.Bind("move_up", engine.Binding{Keys: []ebiten.Key{ebiten.KeyW, ebiten.KeyArrowUp}})
	engine.Bind("move_down", engine.Binding{Keys: []ebiten.Key{ebiten.KeyS, ebiten.KeyArrowDown}})
	engine.Bind("move_left", engine.Binding{Keys: []ebiten.Key{ebiten.KeyA, ebiten.KeyArrowLeft}})
	engine.Bind("move_right", engine.Binding{Keys: []ebiten.Key{ebiten.KeyD, ebiten.KeyArrowRight}})
	engine.Bind("attack", engine.Binding{
		Keys:         []ebiten.Key{ebiten.KeyJ},
		MouseButtons: []ebiten.MouseButton{ebiten.MouseButtonLeft},
	})
	engine.Bind("pause", engine.Binding{Keys: []ebiten.Key{ebiten.KeyEscape}})
	engine.Bind("ui_accept", engine.Binding{Keys: []ebiten.Key{ebiten.KeyEnter, ebiten.KeySpace}})
	engine.Bind("debug", engine.Binding{Keys: []ebiten.Key{ebiten.KeyF3}})
	// Menu navigation is its own pair of actions (not the gameplay move_* ones),
	// so rebinding movement can never affect menu navigation. Fixed keys.
	engine.Bind("menu_up", engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowUp, ebiten.KeyW}})
	engine.Bind("menu_down", engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowDown, ebiten.KeyS}})
	engine.Bind("zoom_in", engine.Binding{Keys: []ebiten.Key{ebiten.KeyE}})
	engine.Bind("zoom_out", engine.Binding{Keys: []ebiten.Key{ebiten.KeyQ}})

	eng.Scenes.Goto(game.NewArena(eng.Camera))

	// Persistent overlay (menu + hotkeys) survives scene swaps; raise its z so it
	// draws on top of the gameplay scene. Single-player => pausable.
	eng.Scenes.Persistent.SetZIndex(1000)
	eng.Scenes.Persistent.AddChild(game.NewPauseMenu(eng, true, func() {
		eng.Scenes.Goto(game.NewArena(eng.Camera))
	}))

	if err := eng.Run("osen roguelike"); err != nil {
		log.Fatal(err)
	}
}
