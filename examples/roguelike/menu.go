package main

import (
	"image/color"
	"log"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/level"
	"osen/examples/roguelike/internal/netcode"
)

const menuLineH = 22 // vertical spacing between menu items

// Row prefixes: the selected row gets an arrow, the rest are indented to match.
const (
	prefixIdle = "   "
	prefixSel  = " > "
)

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

	page   int // 0 root, 1 co-op submenu, 2 LAN list, 3 world name, 4 manual address
	sel    int
	choice mainChoice
	picked bool

	addr core.TextField // typed join address (page 4); empty means use the default

	disc        *netcode.Discovery  // LAN scan, live only while the LAN list page is open
	discStarted bool                // scan launch attempted (once per visit to the page)
	servers     []netcode.LANServer // last poll of discovered servers
	joinSel     int                 // 0..len(servers)-1 = a server, len = the "manual entry" option

	worldName core.TextField // typed world name (page 3); empty means the default
	worldNext mainChoice     // what to launch after naming the world (Play or Host)
	worldBack int            // page to return to if naming is cancelled

	settings *level.SettingsMenu // non-nil while the settings screen is up
}

func (m *mainMenu) Update() error {
	if m.settings != nil {
		m.settings.Update()

		return nil
	}

	if m.page == 3 {
		return m.updateWorldName()
	}

	if m.page == 2 {
		return m.updateJoin()
	}

	if m.page == 4 {
		return m.updateManual()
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

	if m.settings != nil {
		m.settings.Draw(screen)

		return
	}

	s := core.UIScale(h)
	lineH := menuLineH * s
	x := w/2 - 90*s
	y := h/2 - 48*s

	engine.DrawText(
		screen,
		i18n.T("game.title"),
		engine.TextOptions{X: x, Y: y - lineH*2},
	)

	if m.page == 3 {
		m.drawWorldName(screen, x, y, s)

		return
	}

	if m.page == 2 {
		m.drawJoin(screen, x, y, s)

		return
	}

	if m.page == 4 {
		m.drawManual(screen, x, y, s)

		return
	}

	for i, item := range m.items() {
		clr := color.Color(color.RGBA{R: 190, G: 190, B: 190, A: 255})
		prefix := prefixIdle

		if i == m.sel {
			clr = color.White
			prefix = prefixSel
		}

		engine.DrawText(screen, prefix+item, engine.TextOptions{
			X: x, Y: y + float64(i)*lineH, Color: clr,
		})
	}
}

// Layout reports the chosen resolution (not a fixed size) so the menu renders at
// the picked size too -- it has no Engine/camera, it just centres text on the
// screen, so this is all it needs to honour the setting.
func (m *mainMenu) Layout(int, int) (int, int) { return level.ResolutionSize() }

func (m *mainMenu) items() []string {
	if m.page == 0 {
		return []string{
			i18n.T("menu.play"),
			i18n.T("menu.play_coop"),
			i18n.T("menu.settings"),
			i18n.T("menu.exit"),
		}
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
			// Same settings screen as in-game, minus a running Engine (nil: no
			// camera to recenter; the menu's Layout tracks resolutionIndex).
			m.settings = level.NewSettingsMenu(nil, func() { m.settings = nil })
		case 3:
			m.choice, m.picked = choiceExit, true
		}

		return
	}

	switch m.sel {
	case 0:
		m.toWorldName(choiceHost, 1) // name the world, then host it
	case 1:
		m.page, m.joinSel, m.discStarted = 2, 0, false // open the join page (LAN list + manual)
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

// updateJoin runs the LAN list page: a live list of discovered servers, with a
// final "enter address manually" option that opens the typed-address page. Up/down
// pick a row, Enter joins the selected server (or opens manual entry), Esc returns
// to the co-op submenu.
func (m *mainMenu) updateJoin() error {
	m.startDiscovery() // first frame on this page: launch the scan (once)

	if m.disc != nil {
		m.servers = m.disc.Servers()
	}

	manual := len(m.servers) // the "manual entry" option sits after the discovered servers

	if engine.IsActionJustPressed("pause") {
		m.leaveJoin()
		m.page, m.sel = 1, 1

		return nil
	}

	switch {
	case engine.IsActionJustPressed("menu_up"):
		m.joinSel = (m.joinSel - 1 + manual + 1) % (manual + 1)
	case engine.IsActionJustPressed("menu_down"):
		m.joinSel = (m.joinSel + 1) % (manual + 1)
	}

	if engine.IsActionJustPressed("ui_accept") {
		if m.joinSel < manual {
			m.addr.Text = m.servers[m.joinSel].Addr // join the picked server
			m.stopDiscovery()
			m.choice, m.picked = choiceJoin, true

			return m.launch()
		}

		// "Enter address manually": stop scanning and open the typed-address page.
		m.stopDiscovery()
		m.page, m.addr.Text = 4, ""
	}

	return nil
}

// updateManual runs the typed join-address page (reached from the LAN list's
// "enter address manually" option): type to edit, Enter joins, Esc returns to the
// LAN list and restarts the scan.
func (m *mainMenu) updateManual() error {
	if engine.IsActionJustPressed("pause") {
		m.page, m.joinSel, m.discStarted = 2, 0, false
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

// startDiscovery launches the LAN scan the first frame the join page is shown.
// One attempt per visit: if the socket can't open, the manual row still works.
func (m *mainMenu) startDiscovery() {
	if m.discStarted {
		return
	}

	m.discStarted = true

	d, err := netcode.NewDiscovery()
	if err != nil {
		log.Println("LAN discovery off:", err)

		return
	}

	m.disc = d
}

func (m *mainMenu) stopDiscovery() {
	if m.disc != nil {
		m.disc.Close()
		m.disc = nil
	}
}

// leaveJoin stops the scan and clears the page state on the way back to the menu.
func (m *mainMenu) leaveJoin() {
	m.stopDiscovery()
	m.servers = nil
	m.addr.Text = ""
}

// drawWorldName renders the world-name entry page (page 3).
func (m *mainMenu) drawWorldName(screen *ebiten.Image, x, y, s float64) {
	lineH := menuLineH * s

	engine.DrawText(screen, i18n.T("menu.world_name"), engine.TextOptions{X: x, Y: y})
	engine.DrawText(screen, "> "+m.worldName.Render(), engine.TextOptions{
		X: x, Y: y + lineH, Color: color.White,
	})
	engine.DrawText(
		screen,
		i18n.Tf("menu.world_hint", defaultWorld),
		engine.TextOptions{
			X:     x,
			Y:     y + lineH*3,
			Color: color.RGBA{R: 140, G: 140, B: 140, A: 255},
		},
	)
}

// drawJoin renders the join page: the discovered LAN servers (or a "searching"
// note while none are known) above the manual-address row, with the selected
// row highlighted.
func (m *mainMenu) drawJoin(screen *ebiten.Image, x, y, s float64) {
	grey := color.RGBA{R: 190, G: 190, B: 190, A: 255}
	dim := color.RGBA{R: 140, G: 140, B: 140, A: 255}
	lineH := menuLineH * s

	engine.DrawText(screen, i18n.T("menu.lan_title"), engine.TextOptions{X: x, Y: y})

	row := y + lineH

	if len(m.servers) == 0 {
		engine.DrawText(
			screen,
			i18n.T("menu.lan_searching"),
			engine.TextOptions{X: x, Y: row, Color: dim},
		)
	}

	for i, srv := range m.servers {
		label := srv.World
		if srv.Hero != "" {
			label += " — " + srv.Hero
		}

		clr, prefix := color.Color(grey), prefixIdle
		if i == m.joinSel {
			clr, prefix = color.White, prefixSel
		}

		engine.DrawText(
			screen,
			prefix+label,
			engine.TextOptions{X: x, Y: row, Color: clr},
		)
		row += lineH
	}

	// The "enter address manually" option, one line below the list: a navigation
	// row (it opens the typed-address page), not an inline field.
	clr, prefix := color.Color(grey), prefixIdle
	if m.joinSel == len(m.servers) {
		clr, prefix = color.White, prefixSel
	}

	engine.DrawText(screen, prefix+i18n.T("menu.lan_manual"),
		engine.TextOptions{X: x, Y: row + lineH, Color: clr})

	engine.DrawText(screen, i18n.T("menu.lan_hint"),
		engine.TextOptions{X: x, Y: row + lineH*3, Color: dim})
}

// drawManual renders the typed join-address page (the old single-field entry).
func (m *mainMenu) drawManual(screen *ebiten.Image, x, y, s float64) {
	lineH := menuLineH * s

	engine.DrawText(screen, i18n.T("menu.server_address"), engine.TextOptions{X: x, Y: y})
	engine.DrawText(screen, "> "+m.addr.Render(), engine.TextOptions{
		X: x, Y: y + lineH, Color: color.White,
	})
	engine.DrawText(screen, i18n.Tf("menu.join_hint", m.app.addr), engine.TextOptions{
		X: x, Y: y + lineH*3, Color: color.RGBA{R: 140, G: 140, B: 140, A: 255},
	})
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
		srv, addr, err := startServer(m.app.addr, m.world())
		if err != nil {
			return err
		}

		m.app.server = srv

		// connect to the address the server actually bound (may differ from the
		// requested one if that port was taken); join-retry covers the startup race
		if err := m.app.connectClient(addr); err != nil {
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
