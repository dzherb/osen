package player

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// Heart HUD layout. One heart = hpPerHeart HP; a partial heart shows the unmet
// fraction as grey from the top down. ponytail: plain squares, not heart art.
const (
	hpPerHeart = 10
	heartSize  = 22
	heartGap   = 4
	heartPad   = 8
)

var (
	heartFull  = color.RGBA{R: 220, G: 40, B: 60, A: 255} //nolint:gochecknoglobals
	heartEmpty = color.RGBA{R: 70, G: 70, B: 80, A: 255}  //nolint:gochecknoglobals
)

// HUD draws the player's hearts (top-right) and the controls hint, both in
// screen space (fixed, unaffected by the camera since they use absolute coords).
type HUD struct {
	engine.BaseNode

	player *Player
}

func NewHUD(p *Player) *HUD {
	h := engine.InitNode(&HUD{player: p})
	h.SetName("HUD")
	h.SetZIndex(core.ZOverlay) // above every entity's DepthZ, so the player can't draw over it

	return h
}

func (h *HUD) Draw(screen *ebiten.Image) {
	s := core.UIScale(float64(screen.Bounds().Dy()))

	drawHearts(screen, h.player.HP, h.player.Max, s)

	controls := "WASD/arrows: move   J / LMB: attack   Q/E: zoom"
	if h.player.IsDead() {
		controls = "DEAD\n" + controls
	}

	engine.DrawText(screen, controls, engine.TextOptions{X: 8 * s, Y: 8 * s})
}

func drawHearts(screen *ebiten.Image, hp, maxHP int, s float64) {
	hearts := (maxHP + hpPerHeart - 1) / hpPerHeart // round up
	if hearts <= 0 {
		return
	}

	size, gap, pad := heartSize*s, heartGap*s, heartPad*s

	totalW := float64(hearts)*size + float64(hearts-1)*gap
	startX := float64(screen.Bounds().Dx()) - pad - totalW
	y := pad

	for i := range hearts {
		x := startX + float64(i)*(size+gap)
		frac := core.Clamp01(float64(hp-i*hpPerHeart) / hpPerHeart)

		core.FillRect(screen, x, y, size, size, heartEmpty) // grey base
		fh := size * frac                                   // red fills from the bottom up
		core.FillRect(screen, x, y+size-fh, size, fh, heartFull)
	}
}
