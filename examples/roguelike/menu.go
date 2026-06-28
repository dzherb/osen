package main

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/netcode"
	"osen/examples/roguelike/internal/world"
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

	page   int // 0 = root, 1 = co-op submenu, 2 = join address entry
	sel    int
	choice mainChoice
	picked bool

	addr string // typed join address; empty means use the default
}

func (m *mainMenu) Update() error {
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

func (m *mainMenu) Layout(int, int) (int, int) { return world.ViewW, world.ViewH }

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
			m.choice, m.picked = choicePlay, true
		case 1:
			m.page, m.sel = 1, 0
		case 2:
			m.choice, m.picked = choiceExit, true
		}

		return
	}

	switch m.sel {
	case 0:
		m.choice, m.picked = choiceHost, true
	case 1:
		m.page = 2 // ask for the address before joining
	case 2:
		m.page, m.sel = 0, 0
	}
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

	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) && m.addr != "" {
		m.addr = m.addr[:len(m.addr)-1]
	}

	m.addr += string(ebiten.AppendInputChars(nil))

	return nil
}

// launch builds the picked mode and swaps it in as the running game (Exit quits
// the loop). Host first spawns the child server and remembers it on the app so
// the loop can kill it on exit.
func (m *mainMenu) launch() error {
	switch m.choice {
	case choicePlay:
		m.app.cur = buildSP(m.app)
	case choiceHost:
		srv, err := startServer(m.app.addr)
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
