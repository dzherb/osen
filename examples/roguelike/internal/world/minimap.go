package world

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

const (
	miniCell = 14
	miniGap  = 3
	miniPad  = 8
	miniTop  = 38 // below the hearts (top-right)
)

var (
	miniRoomColor    = color.RGBA{R: 80, G: 80, B: 95, A: 220}   //nolint:gochecknoglobals
	miniCurrentColor = color.RGBA{R: 230, G: 210, B: 90, A: 255} //nolint:gochecknoglobals
)

// Minimap draws the floor layout top-right (below the hearts), highlighting the
// room the player is currently in. Screen-space, so the camera doesn't move it.
type Minimap struct {
	engine.BaseNode

	cells  map[cell]bool
	player *player.Player

	minGX, minGY int // grid origin, so negative coords map to a 0-based draw grid
	cols, rows   int
}

func NewMinimap(cells map[cell]bool, p *player.Player) *Minimap {
	m := engine.InitNode(&Minimap{cells: cells, player: p})
	m.SetName("Minimap")
	m.SetZIndex(core.ZOverlay) // above every entity's DepthZ, like the HUD

	first := true
	maxGX, maxGY := 0, 0

	for c := range cells {
		if first {
			m.minGX, m.minGY, maxGX, maxGY = c.gx, c.gy, c.gx, c.gy
			first = false

			continue
		}

		m.minGX = min(m.minGX, c.gx)
		m.minGY = min(m.minGY, c.gy)
		maxGX = max(maxGX, c.gx)
		maxGY = max(maxGY, c.gy)
	}

	m.cols = maxGX - m.minGX + 1
	m.rows = maxGY - m.minGY + 1

	return m
}

func (m *Minimap) Draw(screen *ebiten.Image) {
	var current cell
	if room, ok := m.player.Room().(*Room); ok {
		current = room.Cell
	}

	gridW := float64(m.cols*(miniCell+miniGap) - miniGap)
	baseX := float64(screen.Bounds().Dx()) - miniPad - gridW
	baseY := float64(miniTop)

	for c := range m.cells {
		clr := color.Color(miniRoomColor)
		if c == current {
			clr = miniCurrentColor
		}

		x := baseX + float64((c.gx-m.minGX)*(miniCell+miniGap))
		y := baseY + float64((c.gy-m.minGY)*(miniCell+miniGap))
		core.FillRect(screen, x, y, miniCell, miniCell, clr)
	}
}
