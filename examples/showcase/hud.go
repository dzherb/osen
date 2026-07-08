package main

import (
	"fmt"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"osen/engine"
)

// LevelManager lives in the Persistent bucket and owns the global hotkeys:
// scene switching, pause, and live mixer tweaks. It holds the engine and the
// shared resources so it can build a fresh level on demand.
type LevelManager struct {
	engine.BaseNode

	eng *engine.Engine
	res res
}

func NewLevelManager(eng *engine.Engine, r res) *LevelManager {
	m := engine.InitNode(&LevelManager{eng: eng, res: r})
	m.SetName("LevelManager")

	return m
}

func (g *LevelManager) Update(dt float64) {
	if inpututil.IsKeyJustPressed(ebiten.Key1) {
		g.eng.Scenes.Goto(newFirstLevel(g.eng.Camera, g.res))
	}

	if inpututil.IsKeyJustPressed(ebiten.Key2) {
		g.eng.Scenes.Goto(newSecondLevel(g.eng.Camera, g.res))
	}

	// Level 3 goes through a loading screen first (see newLoadingScene).
	if inpututil.IsKeyJustPressed(ebiten.Key3) {
		eng, r := g.eng, g.res
		g.eng.Scenes.Goto(newLoadingScene(eng, r, func() engine.Node {
			return newThirdLevel(eng.Camera, r)
		}))
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyP) {
		g.eng.Paused = !g.eng.Paused
	}

	// F3 toggles the engine debug overlay (FPS/TPS + per-node labels; Player
	// shows a custom one via DebugInfo()).
	if inpututil.IsKeyJustPressed(ebiten.KeyF3) {
		g.eng.Debug = !g.eng.Debug
	}

	// Global volume, all through the engine mixer -- no reference to any audio
	// node: [ ] music, , . sfx, M toggles Master.
	adjustBus("music", ebiten.KeyBracketLeft, ebiten.KeyBracketRight)
	adjustBus("sfx", ebiten.KeyComma, ebiten.KeyPeriod)

	if inpututil.IsKeyJustPressed(ebiten.KeyM) {
		if engine.MasterVolume() > 0 {
			engine.SetMasterVolume(0)
		} else {
			engine.SetMasterVolume(1)
		}
	}
}

// adjustBus nudges a mixer bus down/up by one step on key edges (SetBusVolume
// clamps to [0,1]).
func adjustBus(bus string, down, up ebiten.Key) {
	switch {
	case inpututil.IsKeyJustPressed(down):
		engine.SetBusVolume(bus, engine.BusVolume(bus)-volumeStep)
	case inpututil.IsKeyJustPressed(up):
		engine.SetBusVolume(bus, engine.BusVolume(bus)+volumeStep)
	}
}

// HUD is a screen-space overlay drawn with engine.DrawText. It lives in the
// Persistent bucket so it survives scene switches, and uses the immediate-mode
// helper (not a Label node) because it reads no transform -- it pins text to
// fixed pixels regardless of the camera.
type HUD struct {
	engine.BaseNode

	eng *engine.Engine
}

func NewHUD(eng *engine.Engine) *HUD {
	h := engine.InitNode(&HUD{eng: eng})
	h.SetName("HUD")

	return h
}

func (h *HUD) Draw(screen *ebiten.Image) {
	engine.DrawText(
		screen,
		"1/2/3: level   P: pause   F3: debug   Q/E: zoom   [ ]: music   ,.: sfx   M: mute",
		engine.TextOptions{X: 8, Y: 8},
	)

	engine.DrawText(screen, fmt.Sprintf("music %d%%   sfx %d%%   master %d%%",
		pct(engine.BusVolume("music")), pct(engine.BusVolume("sfx")), pct(engine.MasterVolume())),
		engine.TextOptions{X: 8, Y: 28})

	if h.eng.Paused {
		engine.DrawText(screen, "PAUSED", engine.TextOptions{
			X: 8, Y: 48, Color: color.RGBA{R: 255, G: 210, B: 90, A: 255},
		})
	}
}

// pct renders a 0..1 gain as a rounded percentage.
func pct(v float64) int { return int(v*100 + 0.5) }
