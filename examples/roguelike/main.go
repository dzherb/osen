// Command roguelike is a co-op melee dungeon crawler built on the osen engine
// (Binding-of-Isaac-like). Run modes:
//
//	-mode=sp      single-player (default): the full game
//	-mode=server  headless authoritative co-op server
//	-mode=client  co-op client (connects to a server)
//
// Co-op is built in stages; stage 1 is players syncing on a shared arena
// (server-authoritative + client prediction), no enemies yet.
package main

import (
	"flag"
	"log"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/game"
)

const (
	defaultAddr = "localhost:7777"

	tickRate    = 30   // server simulation + broadcast Hz
	interpDelay = 0.08 // client renders this many seconds behind for smoothing
	coopSpeed   = game.PlayerSpeed
)

func main() {
	mode := flag.String("mode", "sp", "sp|server|client")
	addr := flag.String("addr", defaultAddr, "host:port")

	flag.Parse()

	var err error

	switch *mode {
	case "sp":
		err = runSP()
	case "server":
		err = runServer(*addr)
	case "client":
		err = runClient(*addr)
	default:
		log.Fatal("mode must be sp, server or client")
	}

	if err != nil {
		log.Fatal(err)
	}
}

// runSP is the original single-player game.
func runSP() error {
	eng := engine.NewEngine(game.ViewW, game.ViewH)
	eng.Physics = &engine.PhysicsWorld{}
	eng.Camera = engine.NewCamera(game.ViewW, game.ViewH)

	bindGameplay()
	bindMenu()

	eng.Scenes.Goto(game.NewFloor(eng.Camera))

	eng.Scenes.Persistent.SetZIndex(1000)
	eng.Scenes.Persistent.AddChild(game.NewPauseMenu(eng, true, func() {
		eng.Scenes.Goto(game.NewFloor(eng.Camera))
	}))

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

// bindMenu binds the menu/camera actions (single-player only for now).
func bindMenu() {
	engine.Bind("pause", engine.Binding{Keys: []ebiten.Key{ebiten.KeyEscape}})
	engine.Bind("ui_accept", engine.Binding{Keys: []ebiten.Key{ebiten.KeyEnter, ebiten.KeySpace}})
	engine.Bind("debug", engine.Binding{Keys: []ebiten.Key{ebiten.KeyF3}})
	engine.Bind("menu_up", engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowUp, ebiten.KeyW}})
	engine.Bind("menu_down", engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowDown, ebiten.KeyS}})
	engine.Bind("zoom_in", engine.Binding{Keys: []ebiten.Key{ebiten.KeyE}})
	engine.Bind("zoom_out", engine.Binding{Keys: []ebiten.Key{ebiten.KeyQ}})
}
