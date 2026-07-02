// Command lightlab is an isolated visual harness for the engine's lighting: a
// flat checkerboard lit by one warm light through a LightLayer, with no game to
// navigate. Run it to eyeball the gradient:
//
//	go run ./examples/lightlab            # interactive window
//	go run ./examples/lightlab out.png    # render one frame to out.png and exit
//
// The second form renders the real GPU pipeline (multiply + output-dither
// shader) and dumps a PNG, so the lighting look can be checked without a display
// loop -- handy for spotting banding.
package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"os"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"osen/engine"
)

const (
	screenW = 640
	screenH = 480
)

// checker is a flat checkerboard background -- a stand-in for the game floor, so
// banding in the light over a near-uniform surface is easy to see.
type checker struct {
	engine.BaseNode
}

func (c *checker) Draw(screen *ebiten.Image) {
	const tile = 64 // match the game floor tile size

	// Match the roguelike forest floor exactly so banding shows as it does in game.
	dark := color.RGBA{R: 28, G: 28, B: 36, A: 255}
	light := color.RGBA{R: 38, G: 38, B: 50, A: 255}

	for y := 0; y < screenH; y += tile {
		for x := 0; x < screenW; x += tile {
			c := dark
			if (x/tile+y/tile)%2 == 1 {
				c = light
			}

			vector.DrawFilledRect(screen, float32(x), float32(y), tile, tile, c, false)
		}
	}
}

type game struct {
	eng    *engine.Engine
	dump   string // non-empty: write this PNG on frame 3 and exit
	frames int
}

func (g *game) Update() error { return g.eng.Update() }

func (g *game) Draw(screen *ebiten.Image) {
	g.eng.Draw(screen)

	g.frames++
	if g.dump != "" && g.frames >= 3 {
		save(screen, g.dump)
		os.Exit(0)
	}
}

func (g *game) Layout(int, int) (int, int) { return screenW, screenH }

func save(screen *ebiten.Image, path string) {
	buf := make([]byte, screenW*screenH*4)
	screen.ReadPixels(buf)

	img := &image.RGBA{Pix: buf, Stride: screenW * 4, Rect: image.Rect(0, 0, screenW, screenH)}

	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}

	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}

	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}

func main() {
	eng := engine.NewEngine(screenW, screenH)

	scene := engine.NewScene()
	scene.AddChild(engine.InitNode(&checker{}))

	// The game's torch: warm, radius 300, faint bloom -- the exact case that banded.
	warm := engine.NewLight(color.RGBA{R: 255, G: 210, B: 150, A: 255}, 300)
	warm.Glow = 0.1
	warm.Transform().Position = engine.Vector2{X: screenW / 2, Y: screenH / 2}
	scene.AddChild(warm)

	lights := engine.NewLightLayer(color.RGBA{R: 42, G: 48, B: 74, A: 255})
	lights.SetZIndex(100)
	scene.AddChild(lights)

	eng.Scenes.Goto(scene)

	dump := ""
	if len(os.Args) > 1 {
		dump = os.Args[1]
	}

	g := &game{eng: eng, dump: dump}

	ebiten.SetWindowSize(screenW, screenH)
	ebiten.SetWindowTitle("lightlab")

	if err := ebiten.RunGame(g); err != nil {
		log.Fatal(err)
	}
}
