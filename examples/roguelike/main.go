// Command roguelike is a co-op melee dungeon crawler built on the osen engine.
// Run modes:
//
//	-mode=sp      single-player (default): the full game
//	-mode=server  headless authoritative co-op server
//	-mode=client  co-op client (connects to a server)
package main

import (
	"flag"
	"log"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/netcode"
	"osen/examples/roguelike/internal/world"
)

const defaultAddr = "localhost:7777"

func main() {
	mode := flag.String("mode", "sp", "sp|server|client")
	addr := flag.String("addr", defaultAddr, "host:port")

	flag.Parse()

	// Bindings are global engine state; set them once up front (the headless
	// server never reads them, so binding there is harmless).
	bindGameplay()
	bindMenu()

	// Show each node's network identity in the debug overlay (server never draws).
	engine.DebugLabel = core.DebugLabel

	var err error

	switch *mode {
	case "sp":
		err = runSP()
	case "server":
		err = netcode.RunServer(*addr)
	case "client":
		err = netcode.RunClient(*addr)
	default:
		log.Fatal("mode must be sp, server or client")
	}

	if err != nil {
		log.Fatal(err)
	}
}

// runSP is the original single-player game.
func runSP() error {
	eng := engine.NewEngine(world.ViewW, world.ViewH)
	eng.Physics = &engine.PhysicsWorld{}
	eng.Camera = engine.NewCamera(world.ViewW, world.ViewH)

	// The game log lives in Persistent so it survives a restart (and, later,
	// level changes within a session).
	gameLog := world.NewGameLog()

	eng.Scenes.Persistent.SetZIndex(1000)
	eng.Scenes.Persistent.AddChild(gameLog)
	eng.Scenes.Persistent.AddChild(world.NewPauseMenu(eng, true, func() {
		eng.Scenes.Goto(world.NewFloor(eng.Camera, gameLog))
	}))

	eng.Scenes.Goto(world.NewFloor(eng.Camera, gameLog))

	return eng.Run("osen roguelike")
}

// bindGameplay binds the movement/attack actions (used by SP and the co-op
// client; the server reads input off the wire, not the keyboard).
func bindGameplay() {
	engine.Bind("move_up", engine.Binding{Keys: []ebiten.Key{ebiten.KeyW, ebiten.KeyArrowUp}})
	engine.Bind("move_down", engine.Binding{Keys: []ebiten.Key{ebiten.KeyS, ebiten.KeyArrowDown}})
	engine.Bind("move_left", engine.Binding{Keys: []ebiten.Key{ebiten.KeyA, ebiten.KeyArrowLeft}})
	engine.Bind("move_right", engine.Binding{Keys: []ebiten.Key{ebiten.KeyD, ebiten.KeyArrowRight}})
	engine.Bind("attack", engine.Binding{
		Keys:         []ebiten.Key{ebiten.KeyJ},
		MouseButtons: []ebiten.MouseButton{ebiten.MouseButtonLeft},
	})
}

// bindMenu binds the menu/camera actions.
func bindMenu() {
	engine.Bind("pause", engine.Binding{Keys: []ebiten.Key{ebiten.KeyEscape}})
	engine.Bind("ui_accept", engine.Binding{Keys: []ebiten.Key{ebiten.KeyEnter, ebiten.KeySpace}})
	engine.Bind("debug", engine.Binding{Keys: []ebiten.Key{ebiten.KeyF3}})
	engine.Bind("menu_up", engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowUp, ebiten.KeyW}})
	engine.Bind("menu_down", engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowDown, ebiten.KeyS}})
	engine.Bind("zoom_in", engine.Binding{Keys: []ebiten.Key{ebiten.KeyE}})
	engine.Bind("zoom_out", engine.Binding{Keys: []ebiten.Key{ebiten.KeyQ}})
}
