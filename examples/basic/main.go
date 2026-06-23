package main

import (
	"embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"log"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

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

type LevelManager struct {
	engine.BaseNode
	eng *engine.Engine
	res res
}

func NewLevelManager(eng *engine.Engine, r res) *LevelManager {
	return engine.InitNode(&LevelManager{eng: eng, res: r})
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
	return engine.InitNode(&HUD{eng: eng})
}

func (h *HUD) Draw(screen *ebiten.Image) {
	engine.DrawText(screen, "1/2/3: level   P: pause   Q/E: zoom   [ ]: music   ,.: sfx   M: mute",
		engine.TextOptions{X: 8, Y: 8})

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
	g.eng.Scenes.Goto(newFirstLevel(g.eng.Camera, r))

	// A looping AudioPlayer node in the Persistent bucket: autoplays, survives
	// scene switches, and shows the poll/loop side of the audio API (M mutes it).
	music := engine.NewAudioPlayer(pulseLoop())
	music.Loop = true
	music.Autoplay = true
	music.Bus = "music" // its level is the "music" bus, set above and tweakable live
	g.eng.Scenes.Persistent.AddChild(music)

	g.eng.Scenes.Persistent.AddChild(NewLevelManager(g.eng, r))
	g.eng.Scenes.Persistent.AddChild(NewHUD(g.eng))
	g.eng.Scenes.Persistent.SetZIndex(100)

	return g.eng.Run("osen demo")
}

func newFirstLevel(cam *engine.Camera, r res) engine.Node {
	scene := engine.NewScene()

	scene.AddChild(newTileGround())

	// Coins: a real PNG loaded via LoadImage (through the AssetCache). Several
	// sprites pull the same cache key, so the texture is decoded/uploaded once
	// and shared -- load-once-share-many.
	for _, p := range []engine.Vector2{{X: 220, Y: 300}, {X: 300, Y: 320}, {X: 380, Y: 300}} {
		coin := engine.NewSprite(r.cache.Image("assets/coin.png"))
		coin.Transform().Position = p
		coin.SetZIndex(1)
		scene.AddChild(coin)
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
	wall.Transform().Position = engine.Vector2{X: 500, Y: 240}
	wallImg := ebiten.NewImage(20, 200)
	wallImg.Fill(color.RGBA{R: 220, G: 60, B: 120, A: 255})
	wall.AddChild(engine.NewSprite(wallImg))
	scene.AddChild(wall)

	beacon := newBeacon()
	beacon.Transform().Position = engine.Vector2{X: 140, Y: 120}
	scene.AddChild(beacon)

	spawner := NewSpawner(r.spawn)
	spawner.Transform().Position = engine.Vector2{X: 320, Y: 80}
	scene.AddChild(spawner)

	return scene
}

// --- Timer demo: Spawner + Spark -------------------------------------------

// Spawner drops a short-lived Spark on a repeating cadence. It shows the Timer
// node: a repeating Timer child ticks with the tree, and Spawner just polls
// IsFinished() each frame (and TimeLeft() for the readout) -- no hand-rolled
// elapsed counter anywhere.
type Spawner struct {
	engine.BaseNode
	timer    *engine.Timer
	sparkImg *ebiten.Image
	spawnSnd *engine.Sound
	n        int
}

func NewSpawner(spawnSnd *engine.Sound) *Spawner {
	s := engine.InitNode(&Spawner{spawnSnd: spawnSnd})

	s.timer = engine.NewTimer(0.8, false) // repeating
	s.AddChild(s.timer)

	s.sparkImg = ebiten.NewImage(10, 10) // one shared image for every spark
	s.sparkImg.Fill(color.RGBA{R: 255, G: 230, B: 120, A: 255})

	return s
}

func (s *Spawner) Update(_ float64) {
	if !s.timer.IsFinished() {
		return
	}

	spark := NewSpark(s.sparkImg)
	// Deterministic spread, so the demo needs no rng import.
	spark.Transform().Position = engine.Vector2{X: float64((s.n*53)%200 - 100)}
	s.n++

	s.spawnSnd.PlayVolume(0.4) // softer than the click
	s.AddChild(spark)          // safe: adding to our own children from our own Update
}

func (s *Spawner) Draw(screen *ebiten.Image) {
	engine.DrawText(screen, fmt.Sprintf("next spark: %.1fs", s.timer.TimeLeft()),
		engine.TextOptions{X: 8, Y: 68})
}

// Spark drifts down and removes itself when its one-shot lifetime Timer fires.
// It owns no draw code -- a Sprite child handles visuals -- so all it does is
// move and poll life.IsFinished().
type Spark struct {
	engine.BaseNode
	life *engine.Timer
}

func NewSpark(img *ebiten.Image) *Spark {
	s := engine.InitNode(&Spark{})

	s.life = engine.NewTimer(1.5, true) // one-shot lifetime
	s.AddChild(s.life)
	s.AddChild(engine.NewSprite(img))

	return s
}

func (s *Spark) Update(dt float64) {
	s.Transform().Position.Y += 80 * dt // drift down

	if s.life.IsFinished() {
		s.QueueFree()
	}
}

// newBeacon is a frame-by-frame AnimatedSprite demo: a 6-frame sheet built
// procedurally (color cycling through the spectrum), sliced by TileSet and fed
// to AnimatedSprite at 8 fps. Same fill-an-image trick as the rest of the demo.
func newBeacon() *engine.AnimatedSprite {
	const (
		size   = 24
		frames = 6
	)

	sheet := ebiten.NewImage(size*frames, size)
	for i := range frames {
		hue := float64(i) / frames
		r, g, b := hsv(hue)
		sheet.SubImage(image.Rect(i*size, 0, (i+1)*size, size)).(*ebiten.Image).
			Fill(color.RGBA{R: r, G: g, B: b, A: 255})
	}

	ts := engine.NewTileSet(sheet, size, size)

	imgs := make([]*ebiten.Image, frames)
	for i := range imgs {
		imgs[i] = ts.Frame(i)
	}

	return engine.NewAnimatedSprite(imgs, 8)
}

// hsv maps hue in [0,1) (full sat/value) to RGB -- just enough to make the
// beacon cycle visibly, not a general color library.
func hsv(h float64) (r, g, b uint8) {
	i := int(h * 6)
	f := h*6 - float64(i)
	v, q := 255.0, 255.0*(1-f)
	t := 255.0 * f

	switch i % 6 {
	case 0:
		return uint8(v), uint8(t), 0
	case 1:
		return uint8(q), uint8(v), 0
	case 2:
		return 0, uint8(v), uint8(t)
	case 3:
		return 0, uint8(q), uint8(v)
	case 4:
		return uint8(t), 0, uint8(v)
	default:
		return uint8(v), 0, uint8(q)
	}
}

func newSecondLevel(cam *engine.Camera, r res) engine.Node {
	scene := engine.NewScene()

	player := NewPlayer(cam, r.click)
	player.Transform().Position = engine.Vector2{X: 320, Y: 240}
	player.SetZIndex(-1)
	scene.AddChild(player)

	wallImg := ebiten.NewImage(30, 100)
	wallImg.Fill(color.RGBA{R: 20, G: 220, B: 220, A: 255})
	wall := engine.NewSprite(wallImg)
	wall.Transform().Position = engine.Vector2{X: 500, Y: 140}
	scene.AddChild(wall)

	wallHitbox := engine.NewCollisionShape(engine.RectShape{HalfWidth: 10, HalfHeight: 100})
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

	return engine.InitNode(&LoadingScene{eng: eng, loader: loader, build: build, px: px})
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
	scene := engine.NewScene()

	scene.AddChild(newTileGround())

	for row := range 3 {
		for col := range 6 {
			coin := engine.NewSprite(r.cache.Image("assets/coin.png"))
			coin.Transform().Position = engine.Vector2{
				X: 140 + float64(col)*72,
				Y: 150 + float64(row)*90,
			}
			coin.SetZIndex(1)
			scene.AddChild(coin)
		}
	}

	player := NewPlayer(cam, r.click)
	player.Transform().Position = engine.Vector2{X: 320, Y: 240}
	player.SetZIndex(2)
	scene.AddChild(player)
	scene.AddChild(NewCameraRig(cam, player))

	label := engine.NewLabel("LEVEL 3 - assets loaded")
	label.Transform().Position = engine.Vector2{X: 200, Y: 70}
	label.SetZIndex(5)
	scene.AddChild(label)

	return scene
}

// --- Camera rig -------------------------------------------------------------

// CameraRig is a node that drives engine.Camera: it eases the camera toward a
// target each frame (smooth follow) and zooms on Q/E. It holds the camera and
// target as plain typed fields -- the camera is a field on Engine, not a node,
// so a small rig node like this is the idiomatic place to move it from.
type CameraRig struct {
	engine.BaseNode
	cam    *engine.Camera
	target engine.Node
}

func NewCameraRig(cam *engine.Camera, target engine.Node) *CameraRig {
	return engine.InitNode(&CameraRig{cam: cam, target: target})
}

func (r *CameraRig) Update(dt float64) {
	// Frame-rate independent ease toward the target's world position. Reading
	// GlobalTransform here is safe: outside DrawTree it is world space.
	const follow = 0.0008 // smaller = snappier

	t := 1 - math.Pow(follow, dt)
	want := r.target.GlobalTransform().Position
	r.cam.Position = r.cam.Position.Lerp(want, t)

	switch {
	case ebiten.IsKeyPressed(ebiten.KeyE):
		r.cam.Zoom = math.Min(r.cam.Zoom*(1+dt), 4)
	case ebiten.IsKeyPressed(ebiten.KeyQ):
		r.cam.Zoom = math.Max(r.cam.Zoom*(1-dt), 0.25)
	}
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

// --- Player ---------------------------------------------------------------

// Player is a custom node that doubles as a physics body. It embeds the same
// mixins the engine's own nodes do -- HoverState (so it's pickable directly,
// no separate hitbox child), CollisionState, and RigidBody (so PhysicsWorld
// moves it and the static wall blocks it). GravityScale stays 0: this demo is
// top-down, the body just gives us solid wall collision. HP/Speed are plain
// typed fields, no `any` anywhere.
type Player struct {
	engine.BaseNode
	engine.HoverState
	engine.CollisionState
	engine.RigidBody

	Sprite    *engine.Sprite
	HealthBar *HealthBar

	normalImage *ebiten.Image
	hoverImage  *ebiten.Image
	clickSnd    *engine.Sound

	cam      *engine.Camera
	HP       int
	MaxHP    int
	Speed    float64
	dragging bool
}

func NewPlayer(cam *engine.Camera, clickSnd *engine.Sound) *Player {
	normal := ebiten.NewImage(32, 32)
	normal.Fill(color.RGBA{R: 80, G: 180, B: 255, A: 255})

	hover := ebiten.NewImage(32, 32)
	hover.Fill(color.RGBA{R: 255, G: 210, B: 90, A: 255})

	p := &Player{
		cam: cam, normalImage: normal, hoverImage: hover, clickSnd: clickSnd,
		HP: 100, MaxHP: 100, Speed: 220,
	}
	engine.InitNode(p)

	p.Sprite = engine.NewSprite(normal)
	p.AddChild(p.Sprite)

	p.HealthBar = NewHealthBar(p)
	p.HealthBar.SetZIndex(1) // draw above the sprite (sibling-local z, see picking.go)
	p.AddChild(p.HealthBar)

	orbiter := NewOrbiter(30, 2.2)
	orbiter.SetZIndex(2) // draw above the health bar
	p.AddChild(orbiter)

	return p
}

// Shape/Layer/Mask make Player a Collidable, so picking, collision, and physics
// all see it. The box matches the 32×32 sprite.
func (p *Player) Shape() engine.Shape { return engine.RectShape{HalfWidth: 16, HalfHeight: 16} }
func (p *Player) Layer() uint32       { return 1 }
func (p *Player) Mask() uint32        { return 0xFFFFFFFF }

// Update overrides BaseNode's no-op default; BaseNode.UpdateTree dispatches
// here via the self-trick set up in InitNode.
//
// Note the deliberate split in how input is read: keyboard and raw cursor
// position are read straight from ebiten (nothing about "who's on top"
// needs resolving for those), while hover/click read the player's own
// HoverState, which a centralized z-ordered pass fills in with the answer to
// "is *this* node the topmost thing under the cursor".
func (p *Player) Update(dt float64) {
	if p.IsHovered() {
		p.Sprite.Image = p.hoverImage
	} else {
		p.Sprite.Image = p.normalImage
	}

	if p.JustPressed() {
		p.dragging = true

		p.HP -= 10
		if p.HP < 0 {
			p.HP = 0
		}

		p.clickSnd.Play() // fire-and-forget SFX
		log.Println("ouch, HP:", p.HP)
	}

	p.updateMovement()

	for _, other := range p.JustEntered() {
		log.Println("collision with", other.ID())
	}
}

// updateMovement drives the body by velocity, not by writing position: that
// lets PhysicsWorld push the player out of the wall (try walking into it on
// level 1). Dragging still sets position directly -- physics resolves it the
// same way, so you can't drag through the wall either.
func (p *Player) updateMovement() {
	if p.dragging {
		p.Transform().Position = engine.CursorWorld(p.cam)
		p.Velocity = engine.Vector2{}

		if !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
			p.dragging = false
		}

		return
	}

	var dir engine.Vector2

	if engine.IsActionPressed("move_left") {
		dir.X -= 1
	}

	if engine.IsActionPressed("move_right") {
		dir.X += 1
	}

	if engine.IsActionPressed("move_up") {
		dir.Y -= 1
	}

	if engine.IsActionPressed("move_down") {
		dir.Y += 1
	}

	p.Velocity = dir.Scale(p.Speed)
}

// --- HealthBar --------------------------------------------------------------

// HealthBar is a small custom drawable node that doesn't wrap a Sprite at
// all -- it draws raw rectangles from scratch every frame, reading Owner.HP
// directly (a plain typed field, no casting). Attached as a child of Player,
// it inherits the player's transform automatically: it follows the player
// around, drag included, with zero extra bookkeeping.
type HealthBar struct {
	engine.BaseNode
	Owner  *Player
	Width  float64
	Height float64
	Offset engine.Vector2

	bg, low, high *ebiten.Image
}

func NewHealthBar(owner *Player) *HealthBar {
	mk := func(c color.Color) *ebiten.Image {
		img := ebiten.NewImage(1, 1)
		img.Fill(c)

		return img
	}
	hb := &HealthBar{
		Owner:  owner,
		Width:  40,
		Height: 6,
		Offset: engine.Vector2{Y: -28},
		bg:     mk(color.RGBA{R: 40, G: 40, B: 40, A: 255}),
		low:    mk(color.RGBA{R: 220, G: 70, B: 70, A: 255}),
		high:   mk(color.RGBA{R: 70, G: 200, B: 100, A: 255}),
	}

	return engine.InitNode(hb)
}

func (hb *HealthBar) Draw(screen *ebiten.Image) {
	gt := hb.GlobalTransform()
	sx := gt.Scale.X // camera zoom factor

	w := hb.Width * sx
	h := hb.Height * sx
	pos := engine.Vector2{
		X: gt.Position.X + hb.Offset.X*sx,
		Y: gt.Position.Y + hb.Offset.Y*sx,
	}
	left := pos.X - w/2

	pct := 0.0
	if hb.Owner.MaxHP > 0 {
		pct = float64(hb.Owner.HP) / float64(hb.Owner.MaxHP)
	}

	if pct < 0 {
		pct = 0
	}

	if pct > 1 {
		pct = 1
	}

	draw := func(img *ebiten.Image, x, y, dw, dh float64) {
		if dw <= 0 || dh <= 0 {
			return
		}

		op := &ebiten.DrawImageOptions{}
		op.GeoM.Scale(dw, dh)
		op.GeoM.Translate(x, y)
		screen.DrawImage(img, op)
	}

	draw(hb.bg, left, pos.Y, w, h)

	fill := hb.low
	if pct > 0.5 {
		fill = hb.high
	}

	draw(fill, left, pos.Y, w*pct, h)

	engine.DrawText(screen, fmt.Sprintf("HP %d", hb.Owner.HP),
		engine.TextOptions{X: left, Y: pos.Y - 14})
}

// --- Orbiter ----------------------------------------------------------------

// Orbiter is a small decorative node that spins around its parent. It shows
// Update overriding the node's own local Transform (driving its own
// animation, not reacting to input) plus a from-scratch Draw -- both
// inherited automatically through the parent's global transform, so it
// follows the player around, drag included, without knowing the player
// exists.
type Orbiter struct {
	engine.BaseNode
	pixel  *ebiten.Image
	Radius float64
	Speed  float64 // radians/sec
	angle  float64
}

func NewOrbiter(radius, speed float64) *Orbiter {
	img := ebiten.NewImage(1, 1)
	img.Fill(color.RGBA{R: 255, G: 210, B: 60, A: 255})

	return engine.InitNode(&Orbiter{pixel: img, Radius: radius, Speed: speed})
}

func (o *Orbiter) Update(dt float64) {
	o.angle += o.Speed * dt
	o.Transform().Position = engine.Vector2{
		X: math.Cos(o.angle) * o.Radius,
		Y: math.Sin(o.angle) * o.Radius,
	}
}

func (o *Orbiter) Draw(screen *ebiten.Image) {
	gt := o.GlobalTransform()

	const size = 8.0

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(size, size)
	op.GeoM.Translate(gt.Position.X-size/2, gt.Position.Y-size/2)
	screen.DrawImage(o.pixel, op)
}

// --- Procedural audio -------------------------------------------------------

// tone builds a fading sine beep as a Sound -- the audio counterpart to the
// filled images this demo uses instead of shipping asset files. Samples are
// 16-bit LE stereo at engine.AudioSampleRate, the format NewSoundFromPCM wants.
func tone(freq, dur float64) *engine.Sound {
	n := int(dur * engine.AudioSampleRate)
	buf := make([]byte, 0, n*4)

	for i := range n {
		env := 1 - float64(i)/float64(n) // fade out, kills the click at the end
		s := int16(env * 6000 * math.Sin(2*math.Pi*freq*float64(i)/engine.AudioSampleRate))
		buf = binary.LittleEndian.AppendUint16(buf, uint16(s)) // left
		buf = binary.LittleEndian.AppendUint16(buf, uint16(s)) // right
	}

	return engine.NewSoundFromPCM(buf)
}

// pulseLoop builds a 1-second clip -- a short blip then silence -- so an
// AudioPlayer looping it gives a gentle background tick rather than a drone.
func pulseLoop() *engine.Sound {
	const (
		freq  = 330.0
		blipS = 0.06
	)

	total := engine.AudioSampleRate
	blip := int(blipS * engine.AudioSampleRate)
	buf := make([]byte, 0, total*4)

	for i := range total {
		var s int16

		if i < blip {
			env := 1 - float64(i)/float64(blip)
			s = int16(env * 4000 * math.Sin(2*math.Pi*freq*float64(i)/engine.AudioSampleRate))
		}

		buf = binary.LittleEndian.AppendUint16(buf, uint16(s))
		buf = binary.LittleEndian.AppendUint16(buf, uint16(s))
	}

	return engine.NewSoundFromPCM(buf)
}

func main() {
	game := NewExampleGame()

	if err := game.Run(); err != nil {
		log.Fatal(err)
	}
}
