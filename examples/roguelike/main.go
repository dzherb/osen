// Command roguelike is a co-op melee dungeon crawler built on the osen engine.
// Run modes:
//
//	-mode=menu    main menu (default): pick single-player or co-op host/join
//	-mode=sp      single-player: the full game
//	-mode=server  headless authoritative co-op server
//	-mode=client  co-op client (connects to a server)
package main

import (
	"bytes"
	"flag"
	"log"
	"net"
	"os"
	"os/exec"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/level"
	"osen/examples/roguelike/internal/netcode"
	"osen/examples/roguelike/internal/player"
	"osen/examples/roguelike/internal/world"
)

const (
	defaultAddr  = "localhost:7777"
	defaultWorld = "world" // world name when none is given (flag default / empty menu entry)
)

func main() {
	mode := flag.String("mode", "menu", "menu|sp|server|client")
	addr := flag.String("addr", defaultAddr, "host:port")
	worldName := flag.String("world", defaultWorld, "name of the world to host/play")
	modsDir := flag.String(
		"mods",
		"mods",
		"directory layered over built-in assets (custom locales, etc.)",
	)

	flag.Parse()

	// Layer the mods dir over embedded locales so players can drop in custom
	// languages under <mods>/locales/*.json. Absent dir is harmless — the
	// overlay just falls through to the embedded set.
	i18n.Load(os.DirFS(*modsDir))

	// Bindings are global engine state; set them once up front (the headless
	// server never reads them, so binding there is harmless).
	bindGameplay()
	bindMenu()

	// Show each node's network identity in the debug overlay (server never draws).
	engine.DebugLabel = core.DebugLabel

	if *mode == "server" {
		// Headless: no window, no app wrapper, just the authoritative sim. An
		// explicit -addr must bind exactly (or fail, so a fixed-port deployment is
		// predictable); without it we fall back to a free port if the default is
		// taken.
		bindAddr := *addr

		if !flagPassed("addr") {
			var err error
			if bindAddr, err = freeUDPAddr(*addr); err != nil {
				log.Fatal(err)
			}
		}

		if err := netcode.RunServer(bindAddr, *worldName); err != nil {
			log.Fatal(err)
		}

		return
	}

	start, ok := map[string]startMode{"menu": startMenu, "sp": startSP, "client": startClient}[*mode]
	if !ok {
		log.Fatal("mode must be menu, sp, server or client")
	}

	if err := runApp(*addr, *worldName, start); err != nil {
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

	// histories is the per-world command-recall buffer, kept on the app so it
	// outlives a co-op client rebuilt on reconnect. Keyed by the world's stable
	// identity (single-player reads it locally; co-op learns it from the welcome),
	// so it holds across a rename and an SP->host handoff.
	histories map[core.WorldIdentity]*core.CmdHistory
}

func (a *app) Update() error              { return a.cur.Update() }
func (a *app) Draw(screen *ebiten.Image)  { a.cur.Draw(screen) }
func (a *app) Layout(w, h int) (int, int) { return a.cur.Layout(w, h) }

// historyFor returns the command-recall buffer for a world, creating it once.
// ponytail: kept in memory only; the map is where a disk load/save slots in later.
func (a *app) historyFor(id core.WorldIdentity) *core.CmdHistory {
	if a.histories == nil {
		a.histories = map[core.WorldIdentity]*core.CmdHistory{}
	}

	h := a.histories[id]
	if h == nil {
		h = &core.CmdHistory{}
		a.histories[id] = h
	}

	return h
}

// toMenu drops the current game back to the main menu, stopping the host server
// if this was a hosted session and tearing down a co-op client. Passed into every
// pause menu as its "Main Menu" action.
func (a *app) toMenu() {
	a.closeCur()
	a.killServer()
	a.cur = &mainMenu{app: a}
}

// closeCur tears down the current sub-game if it owns resources (a co-op client's
// goroutines + UDP socket). Other sub-games (menu, single-player) are plain.
func (a *app) closeCur() {
	if c, ok := a.cur.(interface{ Close() }); ok {
		c.Close()
	}
}

// connectClient builds a co-op client for addr and swaps it in as the running
// game, wiring its pause-menu "Main Menu" and the disconnect screen "Reconnect"
// (which just rebuilds the client against the same address). The previous game,
// if any, is torn down first. A failed re-dial leaves the current game in place.
func (a *app) connectClient(addr string) error {
	// The world id isn't known until the welcome, so hand the client the lookup and
	// let it bind history once it learns which world it joined.
	g, err := netcode.BuildClient(
		addr,
		a.historyFor,
		a.toMenu,
		func() { _ = a.connectClient(addr) },
	)
	if err != nil {
		return err
	}

	a.closeCur()
	a.cur = g

	return nil
}

func (a *app) killServer() {
	if a.server != nil {
		_ = a.server.Process.Kill()
		a.server = nil
	}
}

// runApp opens the window and runs the one ebiten loop, starting on the chosen
// sub-game. The menu and the in-game "Main Menu" item swap a.cur during the loop.
func runApp(addr, worldName string, start startMode) error {
	setDefaultFont() // the engine default (basicfont) is ASCII-only; we render Cyrillic
	ebiten.SetWindowSize(level.ViewW, level.ViewH)
	ebiten.SetWindowTitle("osen roguelike")
	ebiten.SetCursorMode(ebiten.CursorModeHidden)

	a := &app{addr: addr}

	switch start {
	case startMenu:
		a.cur = &mainMenu{app: a}
	case startSP:
		a.cur = buildSP(a, worldName)
	case startClient:
		if err := a.connectClient(addr); err != nil {
			return err
		}
	}

	err := ebiten.RunGame(a)

	a.closeCur()   // window closed -> tear down a co-op client if any
	a.killServer() // ...and stop the child server if hosting

	return err
}

// startServer launches a dedicated server as a child process. ponytail: a child
// process (not a goroutine) keeps the headless server and the drawing client from
// fighting over core.Headless -- a process-global -- and over ebiten init. It's
// SIGKILLed when the host window closes; fine until the server has state worth
// saving on shutdown.
func startServer(addr, worldName string) (*exec.Cmd, string, error) {
	// If the requested port is taken (another server, or a stale one), fall back
	// to a free port so hosting still works -- otherwise the child dies on bind
	// and connectClient silently joins the pre-existing server. We return the
	// chosen address so the caller points its own client at it.
	// ponytail: probe-then-release leaves a tiny TOCTOU window before the child
	// rebinds; fine for a local co-op menu, hand the socket off if it ever bites.
	addr, err := freeUDPAddr(addr)
	if err != nil {
		return nil, "", err
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, "", err
	}

	srv := exec.Command(exe, "-mode=server", "-addr="+addr, "-world="+worldName)
	srv.Stdout, srv.Stderr = os.Stdout, os.Stderr

	if err := srv.Start(); err != nil {
		return nil, "", err
	}

	return srv, addr, nil
}

// freeUDPAddr returns addr if its port is free, otherwise addr's host with a
// free port. It probes the port on all interfaces (":port"), matching how
// RunServer binds -- it ignores the host and listens everywhere -- so the probe
// reflects the real bind. The listener is closed before returning so the server
// can bind it (a tiny race, see startServer's ponytail note).
func freeUDPAddr(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}

	if l, err := net.ListenPacket("udp", ":"+port); err == nil {
		_ = l.Close()

		return addr, nil
	}

	l, err := net.ListenPacket("udp", ":0")
	if err != nil {
		return "", err
	}

	_ = l.Close()

	_, free, err := net.SplitHostPort(l.LocalAddr().String())
	if err != nil {
		return "", err
	}

	return net.JoinHostPort(host, free), nil
}

// flagPassed reports whether the named flag was set on the command line (vs left
// at its default), so an explicit -addr can be told apart from the default.
func flagPassed(name string) bool {
	found := false

	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})

	return found
}

// spComplete is single-player chat completion: /commands only, filtered to the
// single-player scope, with no roster (no other players to /kick).
func spComplete(cs *level.CommandSet) func(string) string {
	return func(text string) string {
		return cs.Complete(text, level.CompletionContext{Mode: level.ModeSinglePlayer})
	}
}

// buildSP constructs the single-player engine without starting an ebiten loop, so
// the app can swap it in. The world holds the local hero; the player is spawned
// from it (newLocalPlayer) so its identity survives a restart.
func buildSP(a *app, worldName string) *engine.Engine {
	eng := engine.NewEngine(level.ViewW, level.ViewH)
	eng.Physics = &engine.PhysicsWorld{}
	eng.Camera = engine.NewCamera(level.ViewW, level.ViewH)
	level.ApplyResolution(eng) // carry the last-picked resolution into this session

	w := world.NewWorld(worldName)
	pid := core.LoadOrCreatePlayerIdentity()
	p, isNew := newLocalPlayer(w, pid)

	// The game log lives in Persistent so it survives scene swaps (creation,
	// city<->forest transitions).
	gameLog := level.NewGameLog()

	// The director owns city<->forest transitions and survives scene swaps, so it
	// lives in Persistent too. Players always start in the city. The same director
	// runs the co-op server -- only the host differs.
	spHost := level.NewSinglePlayerHost(eng.Camera, gameLog, p)
	director := level.NewRealityDirector(eng, spHost, level.NewLocalLog(gameLog))

	// First entry into this world: name the hero in a client-only creation scene
	// (an empty backdrop for now; the appearance constructor lands here later)
	// before the player ever spawns on the map. Submitting drops you into the city.
	var nameEntry *level.NameEntry

	nameEntry = level.NewNameEntry(func(name string) {
		// In single-player only your own hero exists, so a name never collides;
		// still, honour the refusal path rather than entering with a stale name.
		if _, ok := world.NameHero(w, pid, p, name); !ok {
			nameEntry.Reject("name.taken")

			return
		}

		director.EnterCity()
	})

	menu := level.NewPauseMenu(eng, true, a.toMenu)
	nameEntry.SuppressWhile(menu.IsOpen) // an open menu takes input priority over naming

	chat := setupSPChat(a, w, p, gameLog, director, menu, nameEntry)

	eng.Scenes.Persistent.SetZIndex(1000)
	eng.Scenes.Persistent.AddChild(gameLog)
	eng.Scenes.Persistent.AddChild(menu)
	eng.Scenes.Persistent.AddChild(chat)
	eng.Scenes.Persistent.AddChild(nameEntry)
	eng.Scenes.Persistent.AddChild(director)

	if isNew {
		eng.Scenes.Goto(engine.NewScene()) // empty creation backdrop until named
		nameEntry.Open()
	} else {
		director.EnterCity()
	}

	return eng
}

// setupSPChat builds and wires the single-player chat overlay: a slash-command
// runs locally against the director (its reply is a personal log line, never
// the shared log); anything else is a chat line, prefixed with the hero's
// name. While open it captures the keyboard (core.InputCaptured) and pins the
// log history. JustClosed (see its doc comment on Chat/PauseMenu) guards the
// Enter/Escape race between chat and menu, regardless of which one's Update
// happens to run first this frame.
func setupSPChat(
	a *app, w *world.World, p *player.Player, gameLog *level.GameLog,
	director *level.RealityDirector, menu *level.PauseMenu, nameEntry *level.NameEntry,
) *level.Chat {
	commands := level.DefaultCommands()
	chat := level.NewChat(func(text string) {
		if level.IsCommand(text) {
			// Echo the command locally so you see what you just typed.
			gameLog.PushCommand(p.Username(), core.NameColor(p.Username()), text)
			commands.Dispatch(text, w.CommandsEnabled, level.CommandContext{
				Mode: level.ModeSinglePlayer, Director: director, Caller: p.Username(),
				Reply: func(line string) { gameLog.Push(line, core.LogPersonal) },
			})

			return
		}

		gameLog.PushChat(p.Username(), core.NameColor(p.Username()), text)
	})
	chat.SuppressWhile(
		func() bool { return menu.IsOpen() || menu.JustClosed() || nameEntry.IsOpen() },
	)
	chat.SuggestWith(spComplete(commands)) // ghost-text + Tab completion for /commands
	chat.WithHistory(a.historyFor(w.ID))   // Up/Down recall, keyed by the world's stable id
	gameLog.PinWhile(chat.IsOpen)
	core.InputCaptured = chat.IsOpen

	menu.SuppressWhile(func() bool { return chat.IsOpen() || chat.JustClosed() })

	return chat
}

// newLocalPlayer spawns the single-player local player, binds it to its hero in w
// (so its name and later its meta persist across a restart), and reports whether
// the hero is new (first entry -> prompt for a name).
func newLocalPlayer(w *world.World, pid core.PlayerIdentity) (*player.Player, bool) {
	p := player.New()
	isNew := world.AdoptHero(w, pid, p)

	return p, isNew
}

// setDefaultFont swaps the engine's ASCII-only default face (basicfont) for the
// Go font, which carries Latin + Cyrillic, so the i18n strings render. It's
// already in the module (golang.org/x/image), so no asset file is shipped.
// ponytail: one face at one size; load a real game font here if the look matters.
func setDefaultFont() {
	src, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		log.Fatal(err)
	}

	engine.DefaultFace = &text.GoTextFace{Source: src, Size: 13}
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
	engine.Bind("chat", engine.Binding{Keys: []ebiten.Key{ebiten.KeyEnter}})
	engine.Bind("debug", engine.Binding{Keys: []ebiten.Key{ebiten.KeyF3}})
	engine.Bind("menu_up", engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowUp, ebiten.KeyW}})
	engine.Bind("menu_down", engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowDown, ebiten.KeyS}})
	engine.Bind("zoom_in", engine.Binding{Keys: []ebiten.Key{ebiten.KeyE}})
	engine.Bind("zoom_out", engine.Binding{Keys: []ebiten.Key{ebiten.KeyQ}})
}
