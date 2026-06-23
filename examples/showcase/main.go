package main

import (
	"embed"
	"log"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// assets is baked into the binary (Godot's res:// packed into the executable);
// LoadImage/LoadFont/AssetCache read from it via the fs.FS interface. The TTF
// alone adds ~145 KB to the binary -- the embed cost is the asset's on-disk
// size; swap embed.FS for os.DirFS to load from disk instead.
//
//go:embed assets
var assets embed.FS

// Initial mixer bus levels and the per-keypress step; the demo tweaks the
// "music" and "sfx" buses live, plus a Master mute (see LevelManager).
const (
	musicBusInit = 0.4
	sfxBusInit   = 1.0
	volumeStep   = 0.1
)

// res bundles the demo's resources -- procedural SFX plus an AssetCache for
// loaded images -- passed explicitly to the scene builders and nodes that use
// them, rather than living in package-level globals.
type res struct {
	click *engine.Sound
	spawn *engine.Sound
	cache *engine.AssetCache
}

type ExampleGame struct {
	eng *engine.Engine
}

func NewExampleGame() *ExampleGame {
	return &ExampleGame{eng: engine.NewEngine(640, 480)}
}

// bindMove binds one directional action to two keys plus a gamepad button.
func bindMove(action string, k1, k2 ebiten.Key, btn ebiten.StandardGamepadButton) {
	engine.Bind(action, engine.Binding{
		Keys:    []ebiten.Key{k1, k2},
		Buttons: []ebiten.StandardGamepadButton{btn},
	})
}

func (g *ExampleGame) Run() error {
	g.eng.Camera = engine.NewCamera(g.eng.ScreenWidth, g.eng.ScreenHeight)
	g.eng.Physics = engine.NewPhysicsWorld() // for solid wall collision (level 1)

	r := res{
		click: tone(880, 0.08),
		spawn: tone(440, 0.06),
		cache: engine.NewAssetCache(assets),
	}
	r.click.Bus = "sfx"
	r.spawn.Bus = "sfx"

	// Theme all text with a loaded TTF (LoadFont via the cache). DefaultFace is
	// the documented one-shot hook -- every DrawText/Label now uses the Go font
	// instead of the built-in bitmap face.
	engine.DefaultFace = r.cache.Font("assets/font.ttf", 13)

	engine.SetBusVolume("music", musicBusInit)
	engine.SetBusVolume("sfx", sfxBusInit)

	// Movement via actions: gameplay reads "move_left" etc., so arrow keys,
	// WASD, and a gamepad d-pad all drive the player without the Player node
	// knowing which device is in use.
	bindMove("move_left", ebiten.KeyArrowLeft, ebiten.KeyA, ebiten.StandardGamepadButtonLeftLeft)
	bindMove("move_right", ebiten.KeyArrowRight, ebiten.KeyD, ebiten.StandardGamepadButtonLeftRight)
	bindMove("move_up", ebiten.KeyArrowUp, ebiten.KeyW, ebiten.StandardGamepadButtonLeftTop)
	bindMove("move_down", ebiten.KeyArrowDown, ebiten.KeyS, ebiten.StandardGamepadButtonLeftBottom)

	// "grab" is the drag button: an action bound to the left mouse button, so the
	// Player polls IsActionPressed("grab") instead of reading ebiten's mouse
	// directly -- the same indirection movement uses, now for a mouse button.
	engine.Bind("grab", engine.Binding{MouseButtons: []ebiten.MouseButton{ebiten.MouseButtonLeft}})

	g.eng.Scenes.Goto(newFirstLevel(g.eng.Camera, r))

	// A looping AudioPlayer node in the Persistent bucket: autoplays, survives
	// scene switches, and shows the poll/loop side of the audio API (M mutes it).
	music := engine.NewAudioPlayer(pulseLoop())
	music.SetName("Music")
	music.Loop = true
	music.Autoplay = true
	music.Bus = "music" // its level is the "music" bus, set above and tweakable live
	g.eng.Scenes.Persistent.AddChild(music)

	g.eng.Scenes.Persistent.AddChild(NewLevelManager(g.eng, r))
	g.eng.Scenes.Persistent.AddChild(NewHUD(g.eng))
	g.eng.Scenes.Persistent.SetZIndex(100)

	return g.eng.Run("osen demo")
}

func main() {
	game := NewExampleGame()

	if err := game.Run(); err != nil {
		log.Fatal(err)
	}
}
