package main

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/level"
	"osen/examples/roguelike/internal/netcode"
)

const menuLineH = 22 // vertical spacing between menu items

type mainChoice int

const (
	choiceExit mainChoice = iota // zero value: window closed without picking
	choicePlay
	choiceHost
	choiceJoin
)

// mainMenu is the first sub-game inside app. On a terminal pick it builds the
// chosen mode and swaps itself out via app.cur (one ebiten loop for the whole
// process), or returns ebiten.Termination to quit.
type mainMenu struct {
	app *app

	page   int // 0 = root, 1 = co-op submenu, 2 = join address entry, 3 = world name
	sel    int
	choice mainChoice
	picked bool

	addr string // typed join address; empty means use the default

	worldName string     // typed world name (page 3); empty means the default
	worldNext mainChoice // what to launch after naming the world (Play or Host)
	worldBack int        // page to return to if naming is cancelled
}

func (m *mainMenu) Update() error {
	if m.page == 3 {
		return m.updateWorldName()
	}

	if m.page == 2 {
		return m.updateAddr()
	}

	items := m.items()

	switch {
	case engine.IsActionJustPressed("menu_up"):
		m.sel = (m.sel - 1 + len(items)) % len(items)
	case engine.IsActionJustPressed("menu_down"):
		m.sel = (m.sel + 1) % len(items)
	}

	if m.page == 1 && engine.IsActionJustPressed("pause") {
		m.page, m.sel = 0, 0

		return nil
	}

	if engine.IsActionJustPressed("ui_accept") {
		m.activate()
	}

	if m.picked {
		return m.launch()
	}

	return nil
}

func (m *mainMenu) Draw(screen *ebiten.Image) {
	w := float64(screen.Bounds().Dx())
	h := float64(screen.Bounds().Dy())

	core.FillRect(screen, 0, 0, w, h, color.RGBA{R: 12, G: 12, B: 16, A: 255})

	x := w/2 - 90
	y := h/2 - 48

	engine.DrawText(screen, "OSEN ROGUELIKE", engine.TextOptions{X: x, Y: y - menuLineH*2})

	if m.page == 3 {
		engine.DrawText(screen, "World name:", engine.TextOptions{X: x, Y: y})
		engine.DrawText(screen, "> "+m.worldName+"_", engine.TextOptions{
			X: x, Y: y + menuLineH, Color: color.White,
		})
		engine.DrawText(
			screen,
			"Enter to start ("+defaultWorld+"), Esc to cancel",
			engine.TextOptions{
				X:     x,
				Y:     y + menuLineH*3,
				Color: color.RGBA{R: 140, G: 140, B: 140, A: 255},
			},
		)

		return
	}

	if m.page == 2 {
		engine.DrawText(screen, "Server address:", engine.TextOptions{X: x, Y: y})
		engine.DrawText(screen, "> "+m.addr+"_", engine.TextOptions{
			X: x, Y: y + menuLineH, Color: color.White,
		})
		engine.DrawText(
			screen,
			"Enter to join ("+m.app.addr+"), Esc to cancel",
			engine.TextOptions{
				X:     x,
				Y:     y + menuLineH*3,
				Color: color.RGBA{R: 140, G: 140, B: 140, A: 255},
			},
		)

		return
	}

	for i, item := range m.items() {
		clr := color.Color(color.RGBA{R: 190, G: 190, B: 190, A: 255})
		prefix := "   "

		if i == m.sel {
			clr = color.White
			prefix = " > "
		}

		engine.DrawText(screen, prefix+item, engine.TextOptions{
			X: x, Y: y + float64(i)*menuLineH, Color: clr,
		})
	}
}

func (m *mainMenu) Layout(int, int) (int, int) { return level.ViewW, level.ViewH }

func (m *mainMenu) items() []string {
	if m.page == 0 {
		return []string{"Play", "Play Co-op", "Exit"}
	}

	return []string{"Host", "Join", "Back"}
}

// activate records a terminal pick in choice+picked (the caller then launches
// it), or navigates between pages.
func (m *mainMenu) activate() {
	if m.page == 0 {
		switch m.sel {
		case 0:
			m.toWorldName(choicePlay, 0) // name the world, then start single-player
		case 1:
			m.page, m.sel = 1, 0
		case 2:
			m.choice, m.picked = choiceExit, true
		}

		return
	}

	switch m.sel {
	case 0:
		m.toWorldName(choiceHost, 1) // name the world, then host it
	case 1:
		m.page = 2 // ask for the address before joining
	case 2:
		m.page, m.sel = 0, 0
	}
}

// toWorldName opens the world-name entry, remembering what to launch afterwards
// and where to return on cancel.
func (m *mainMenu) toWorldName(next mainChoice, back int) {
	m.page, m.worldNext, m.worldBack, m.worldName = 3, next, back, ""
}

// world is the typed world name, or the default if the field was left empty.
func (m *mainMenu) world() string {
	if m.worldName == "" {
		return defaultWorld
	}

	return m.worldName
}

// updateAddr runs the join address text field: type to edit, Backspace deletes,
// Enter joins (empty = default address), Esc returns to the co-op submenu.
func (m *mainMenu) updateAddr() error {
	if engine.IsActionJustPressed("pause") {
		m.page, m.sel, m.addr = 1, 1, ""

		return nil
	}

	if engine.IsActionJustPressed("ui_accept") {
		m.choice, m.picked = choiceJoin, true

		return m.launch()
	}

	m.addr = typeEdit(m.addr)

	return nil
}

// updateWorldName runs the world-name text field: type to edit, Enter starts the
// pending mode (Play or Host) with the name, Esc returns to where it came from.
func (m *mainMenu) updateWorldName() error {
	if engine.IsActionJustPressed("pause") {
		m.page, m.sel, m.worldName = m.worldBack, 0, ""

		return nil
	}

	if engine.IsActionJustPressed("ui_accept") {
		m.choice, m.picked = m.worldNext, true

		return m.launch()
	}

	m.worldName = typeEdit(m.worldName)

	return nil
}

// typeEdit applies one frame of text-field editing to s: Backspace deletes the
// last rune, typed characters append. Shared by the address and world-name fields.
func typeEdit(s string) string {
	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) && s != "" {
		s = s[:len(s)-1]
	}

	return s + string(ebiten.AppendInputChars(nil))
}

// launch builds the picked mode and swaps it in as the running game (Exit quits
// the loop). Host first spawns the child server and remembers it on the app so
// the loop can kill it on exit.
func (m *mainMenu) launch() error {
	switch m.choice {
	case choicePlay:
		m.app.cur = buildSP(m.app, m.world())
	case choiceHost:
		srv, err := startServer(m.app.addr, m.world())
		if err != nil {
			return err
		}

		g, err := netcode.BuildClient(
			m.app.addr,
			m.app.toMenu,
		) // join-retry covers the server's startup race
		if err != nil {
			return err
		}

		m.app.server = srv
		m.app.cur = g
	case choiceJoin:
		addr := m.addr
		if addr == "" {
			addr = m.app.addr
		}

		g, err := netcode.BuildClient(addr, m.app.toMenu)
		if err != nil {
			return err
		}

		m.app.cur = g
	case choiceExit:
		return ebiten.Termination
	}

	return nil
}
