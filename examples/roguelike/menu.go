package main

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/level"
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

	addr core.TextField // typed join address; empty means use the default

	worldName core.TextField // typed world name (page 3); empty means the default
	worldNext mainChoice     // what to launch after naming the world (Play or Host)
	worldBack int            // page to return to if naming is cancelled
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

	engine.DrawText(screen, i18n.T("game.title"), engine.TextOptions{X: x, Y: y - menuLineH*2})

	if m.page == 3 {
		engine.DrawText(screen, i18n.T("menu.world_name"), engine.TextOptions{X: x, Y: y})
		engine.DrawText(screen, "> "+m.worldName.Render(), engine.TextOptions{
			X: x, Y: y + menuLineH, Color: color.White,
		})
		engine.DrawText(
			screen,
			i18n.Tf("menu.world_hint", defaultWorld),
			engine.TextOptions{
				X:     x,
				Y:     y + menuLineH*3,
				Color: color.RGBA{R: 140, G: 140, B: 140, A: 255},
			},
		)

		return
	}

	if m.page == 2 {
		engine.DrawText(screen, i18n.T("menu.server_address"), engine.TextOptions{X: x, Y: y})
		engine.DrawText(screen, "> "+m.addr.Render(), engine.TextOptions{
			X: x, Y: y + menuLineH, Color: color.White,
		})
		engine.DrawText(
			screen,
			i18n.Tf("menu.join_hint", m.app.addr),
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
		return []string{i18n.T("menu.play"), i18n.T("menu.play_coop"), i18n.T("menu.exit")}
	}

	return []string{i18n.T("menu.host"), i18n.T("menu.join"), i18n.T("menu.back")}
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
	m.page, m.worldNext, m.worldBack = 3, next, back
	m.worldName.Text = ""
}

// world is the typed world name, or the default if the field was left empty.
func (m *mainMenu) world() string {
	if m.worldName.Text == "" {
		return defaultWorld
	}

	return m.worldName.Text
}

// updateAddr runs the join address text field: type to edit, Backspace deletes,
// Enter joins (empty = default address), Esc returns to the co-op submenu.
func (m *mainMenu) updateAddr() error {
	if engine.IsActionJustPressed("pause") {
		m.page, m.sel = 1, 1
		m.addr.Text = ""

		return nil
	}

	if engine.IsActionJustPressed("ui_accept") {
		m.choice, m.picked = choiceJoin, true

		return m.launch()
	}

	m.addr.Update()

	return nil
}

// updateWorldName runs the world-name text field: type to edit, Enter starts the
// pending mode (Play or Host) with the name, Esc returns to where it came from.
func (m *mainMenu) updateWorldName() error {
	if engine.IsActionJustPressed("pause") {
		m.page, m.sel = m.worldBack, 0
		m.worldName.Text = ""

		return nil
	}

	if engine.IsActionJustPressed("ui_accept") {
		m.choice, m.picked = m.worldNext, true

		return m.launch()
	}

	m.worldName.Update()

	return nil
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

		m.app.server = srv

		// join-retry covers the server's startup race
		if err := m.app.connectClient(m.app.addr); err != nil {
			return err
		}
	case choiceJoin:
		addr := m.addr.Text
		if addr == "" {
			addr = m.app.addr
		}

		if err := m.app.connectClient(addr); err != nil {
			return err
		}
	case choiceExit:
		return ebiten.Termination
	}

	return nil
}
