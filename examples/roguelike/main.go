// Command roguelike is a co-op melee dungeon crawler built on the osen engine.
// Run modes:
//
//	-mode=menu    main menu (default): pick single-player or co-op host/join
//	-mode=sp      single-player: the full game
//	-mode=server  headless authoritative co-op server
//	-mode=client  co-op client (connects to a server)
package main

import (
	"flag"
	"log"
	"os"
	"os/exec"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/netcode"
	"osen/examples/roguelike/internal/world"
)

const defaultAddr = "localhost:7777"

func main() {
	mode := flag.String("mode", "menu", "menu|sp|server|client")
	addr := flag.String("addr", defaultAddr, "host:port")

	flag.Parse()

	// Bindings are global engine state; set them once up front (the headless
	// server never reads them, so binding there is harmless).
	bindGameplay()
	bindMenu()

	// Show each node's network identity in the debug overlay (server never draws).
	engine.DebugLabel = core.DebugLabel

	if *mode == "server" {
		// Headless: no window, no app wrapper, just the authoritative sim.
		if err := netcode.RunServer(*addr); err != nil {
			log.Fatal(err)
		}

		return
	}

	start, ok := map[string]startMode{"menu": startMenu, "sp": startSP, "client": startClient}[*mode]
	if !ok {
		log.Fatal("mode must be menu, sp, server or client")
	}

	if err := runApp(*addr, start); err != nil {
		log.Fatal(err)
	}
}

// startMode is which sub-game the app opens on.
type startMode int

const (
	startMenu startMode = iota
	startSP
	startClient
)

// app is the single ebiten game for the whole process. ebiten allows only one
// RunGame per process, so the menu and each mode can't each call RunGame; instead
// app delegates to the current sub-game, and the menu (or the in-game "Main Menu"
// item) swaps it in place. server is the child host process to kill on leaving.
type app struct {
	addr   string
	cur    ebiten.Game
	server *exec.Cmd
}

func (a *app) Update() error              { return a.cur.Update() }
func (a *app) Draw(screen *ebiten.Image)  { a.cur.Draw(screen) }
func (a *app) Layout(w, h int) (int, int) { return a.cur.Layout(w, h) }

// toMenu drops the current game back to the main menu, stopping the host server
// if this was a hosted session. Passed into every pause menu as its "Main Menu"
// action. ponytail: a Join client's read/write goroutines + UDP socket leak until
// process exit here; add a done-channel teardown if menu<->join churn ever matters.
func (a *app) toMenu() {
	a.killServer()
	a.cur = &mainMenu{app: a}
}

func (a *app) killServer() {
	if a.server != nil {
		_ = a.server.Process.Kill()
		a.server = nil
	}
}

// runApp opens the window and runs the one ebiten loop, starting on the chosen
// sub-game. The menu and the in-game "Main Menu" item swap a.cur during the loop.
func runApp(addr string, start startMode) error {
	ebiten.SetWindowSize(world.ViewW, world.ViewH)
	ebiten.SetWindowTitle("osen roguelike")

	a := &app{addr: addr}

	switch start {
	case startMenu:
		a.cur = &mainMenu{app: a}
	case startSP:
		a.cur = buildSP(a)
	case startClient:
		g, err := netcode.BuildClient(addr, a.toMenu)
		if err != nil {
			return err
		}

		a.cur = g
	}

	err := ebiten.RunGame(a)

	a.killServer() // window closed -> stop the child server if hosting

	return err
}

// startServer launches a dedicated server as a child process. ponytail: a child
// process (not a goroutine) keeps the headless server and the drawing client from
// fighting over core.Headless -- a process-global -- and over ebiten init. It's
// SIGKILLed when the host window closes; fine until the server has state worth
// saving on shutdown.
func startServer(addr string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}

	srv := exec.Command(exe, "-mode=server", "-addr="+addr)
	srv.Stdout, srv.Stderr = os.Stdout, os.Stderr

	if err := srv.Start(); err != nil {
		return nil, err
	}

	return srv, nil
}

// buildSP constructs the single-player engine without starting an ebiten loop, so
// the app can swap it in.
func buildSP(a *app) *engine.Engine {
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
	}, a.toMenu))

	eng.Scenes.Goto(world.NewFloor(eng.Camera, gameLog))

	return eng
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
