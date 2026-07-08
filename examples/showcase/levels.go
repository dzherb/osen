package main

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

func newFirstLevel(cam *engine.Camera, r res) engine.Node {
	cam.Zoom = 1 // reset any Q/E zoom carried over from the previous level

	scene := engine.NewScene()
	scene.SetName("Level1")

	scene.AddChild(newTileGround())

	// Coins: a real PNG loaded via LoadImage (through the AssetCache). Several
	// sprites pull the same cache key, so the texture is decoded/uploaded once
	// and shared -- load-once-share-many.
	for _, p := range []engine.Vector2{{X: 220, Y: 300}, {X: 300, Y: 320}, {X: 380, Y: 300}} {
		scene.AddChild(newCoin(r.cache.Image("assets/coin.png"), p))
	}

	player := NewPlayer(cam, r.click)
	player.Transform().Position = engine.Vector2{X: 320, Y: 240}
	player.SetZIndex(1)
	scene.AddChild(player)

	// Camera follows the player; Q/E zoom out/in. Picking still works under
	// the camera because the engine converts the cursor screen->world.
	scene.AddChild(NewCameraRig(cam, player))

	// Static body: solid, so the player Body is pushed out of it instead of
	// passing through (try walking into it). The sprite is a child for visuals.
	wall := engine.NewStaticBody(engine.RectShape{HalfWidth: 10, HalfHeight: 100})
	wall.SetName("Wall")
	wall.Transform().Position = engine.Vector2{X: 500, Y: 240}
	wallImg := ebiten.NewImage(20, 200)
	wallImg.Fill(color.RGBA{R: 220, G: 60, B: 120, A: 255})
	wallSprite := engine.NewSprite(wallImg)
	wallSprite.SetName("WallSprite")
	wall.AddChild(wallSprite)
	scene.AddChild(wall)

	beacon := newBeacon()
	beacon.Transform().Position = engine.Vector2{X: 140, Y: 120}
	scene.AddChild(beacon)

	spawner := NewSpawner(r.spawn)
	spawner.Transform().Position = engine.Vector2{X: 320, Y: 80}
	scene.AddChild(spawner)

	return scene
}

func newSecondLevel(cam *engine.Camera, r res) engine.Node {
	cam.Zoom = 1

	scene := engine.NewScene()
	scene.SetName("Level2")

	player := NewPlayer(cam, r.click)
	player.Transform().Position = engine.Vector2{X: 320, Y: 240}
	player.SetZIndex(-1)
	scene.AddChild(player)

	wallImg := ebiten.NewImage(30, 100)
	wallImg.Fill(color.RGBA{R: 20, G: 220, B: 220, A: 255})
	wall := engine.NewSprite(wallImg)
	wall.SetName("Wall")
	wall.Transform().Position = engine.Vector2{X: 500, Y: 140}
	scene.AddChild(wall)

	wallHitbox := engine.NewCollisionShape(engine.RectShape{HalfWidth: 10, HalfHeight: 100})
	wallHitbox.SetName("WallHitbox")
	wall.AddChild(wallHitbox)

	return scene
}

// --- Level 3 behind a loading screen ---------------------------------------

// LoadingScene runs an AssetLoader on a background goroutine and shows a
// progress bar, then switches to the scene built by `build`. It is the whole
// poll API in miniature: Update only checks loader.Done(), Draw reads
// loader.Progress().
type LoadingScene struct {
	engine.BaseNode

	eng    *engine.Engine
	loader *engine.AssetLoader
	build  func() engine.Node
	px     *ebiten.Image
}

func newLoadingScene(eng *engine.Engine, r res, build func() engine.Node) *LoadingScene {
	loader := engine.NewAssetLoader(r.cache).
		Image("assets/coin.png").
		Font("assets/font.ttf", 13)

	// The real assets are tiny and load instantly, so the bar would just flash.
	// These Tasks are a demo-only delay to make loading visible.
	// ponytail: fake work; real games enqueue actual heavy assets/Tasks here.
	for range 6 {
		loader.Task(func() error {
			time.Sleep(300 * time.Millisecond)

			return nil
		})
	}

	loader.Start()

	px := ebiten.NewImage(1, 1)
	px.Fill(color.White)

	scene := engine.InitNode(&LoadingScene{eng: eng, loader: loader, build: build, px: px})
	scene.SetName("LoadingScene")

	return scene
}

func (s *LoadingScene) Update(_ float64) {
	if s.loader.Done() {
		s.eng.Scenes.Goto(s.build())
	}
}

func (s *LoadingScene) Draw(screen *ebiten.Image) {
	const (
		barW = 360.0
		barH = 22.0
	)

	x := (float64(s.eng.ScreenWidth) - barW) / 2
	y := float64(s.eng.ScreenHeight) / 2
	p := s.loader.Progress()

	s.drawBar(screen, x, y, barW, barH, color.RGBA{R: 40, G: 40, B: 50, A: 255})
	s.drawBar(screen, x, y, barW*p, barH, color.RGBA{R: 90, G: 200, B: 120, A: 255})

	engine.DrawText(screen, fmt.Sprintf("Loading level 3… %d%%", pct(p)),
		engine.TextOptions{X: x, Y: y - 22})
}

func (s *LoadingScene) drawBar(screen *ebiten.Image, x, y, w, h float64, c color.Color) {
	if w <= 0 {
		return
	}

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(w, h)
	op.GeoM.Translate(x, y)
	op.ColorScale.ScaleWithColor(c)
	screen.DrawImage(s.px, op)
}

// newThirdLevel is reached after the loading screen: a grid of coins pulled from
// the now-warmed AssetCache, plus a Label in the loaded font.
func newThirdLevel(cam *engine.Camera, r res) engine.Node {
	cam.Zoom = 1

	scene := engine.NewScene()
	scene.SetName("Level3")

	scene.AddChild(newTileGround())

	for row := range 3 {
		for col := range 6 {
			pos := engine.Vector2{X: 140 + float64(col)*72, Y: 150 + float64(row)*90}
			scene.AddChild(newCoin(r.cache.Image("assets/coin.png"), pos))
		}
	}

	player := NewPlayer(cam, r.click)
	player.Transform().Position = engine.Vector2{X: 320, Y: 240}
	player.SetZIndex(2)
	scene.AddChild(player)
	scene.AddChild(NewCameraRig(cam, player))

	label := engine.NewLabel("LEVEL 3 - assets loaded")
	label.SetName("Level3Label")
	label.Transform().Position = engine.Vector2{X: 200, Y: 70}
	label.SetZIndex(5)
	scene.AddChild(label)

	return scene
}

// --- Coins ------------------------------------------------------------------

// newCoin is a coin Sprite with an ambient pulse: a looping Tween that scales
// it up then back down forever. The Then() between the two ScaleTo tracks turns
// them into a sequence (up, then down) instead of running at once; the Tween
// lives as a child so it ticks with the tree.
func newCoin(img *ebiten.Image, pos engine.Vector2) *engine.Sprite {
	coin := engine.NewSprite(img)
	coin.SetName("Coin")
	coin.Transform().Position = pos
	coin.SetZIndex(1)

	pulse := engine.NewTween()
	pulse.SetName("CoinPulse")
	pulse.Loop = true
	pulse.ScaleTo(coin, engine.Vector2{X: 1.25, Y: 1.25}, 0.6).Ease(engine.EaseInOutQuad)
	pulse.Then().ScaleTo(coin, engine.Vector2{X: 1, Y: 1}, 0.6).Ease(engine.EaseInOutQuad)
	coin.AddChild(pulse)

	return coin
}

// --- Tile ground ------------------------------------------------------------

// makeTileSet builds a 3-tile sheet procedurally (grass / dirt / stone), the
// same fill-an-image trick the rest of this demo uses instead of shipping PNG
// assets. One source image => ebiten batches the whole layer.
func makeTileSet() *engine.TileSet {
	const ts = 32

	colors := []color.RGBA{
		{R: 60, G: 160, B: 70, A: 255},   // 0: grass
		{R: 150, G: 110, B: 60, A: 255},  // 1: dirt
		{R: 120, G: 120, B: 130, A: 255}, // 2: stone
	}

	sheet := ebiten.NewImage(ts*len(colors), ts)
	for i, c := range colors {
		sheet.SubImage(image.Rect(i*ts, 0, (i+1)*ts, ts)).(*ebiten.Image).Fill(c)
	}

	return engine.NewTileSet(sheet, ts, ts)
}

// newTileGround fills a 20x15 grid (exactly the 640x480 window at 32px tiles)
// with grass, dirt near the bottom, and scattered stone. Drawn behind
// everything via a low z-index.
func newTileGround() *engine.TileMapLayer {
	const cols, rows = 20, 15

	layer := engine.NewTileMapLayer(makeTileSet(), cols, rows)
	layer.SetName("TileGround")
	layer.SetZIndex(-10)

	for row := range rows {
		for col := range cols {
			idx := 0 // grass
			if row >= rows-3 {
				idx = 1 // dirt
			}

			if (col+row)%7 == 0 {
				idx = 2 // stone
			}

			layer.SetTile(col, row, idx)
		}
	}

	return layer
}
