// Command platformer is a minimal side-scrolling demo of the engine's physics:
// gravity, a player Body driven by velocity, jumping off solid ground, and a
// crate you can shove around. It is the counterpart to examples/showcase (which is
// top-down and shows picking/camera/scenes).
package main

import (
	"image/color"
	"log"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

const (
	screenW, screenH = 640, 480
	playerSpeed      = 220
	jumpSpeed        = 520 // upward launch (subtracted from Y, which grows down)
)

func main() {
	eng := engine.NewEngine(screenW, screenH)
	eng.Physics = engine.NewPhysicsWorld()

	// Actions instead of hard-wired keys: gameplay below asks for "move_left"/
	// "jump", so the bindings (keyboard + gamepad) live here and nowhere else.
	engine.Bind("move_left", engine.Binding{
		Keys:    []ebiten.Key{ebiten.KeyArrowLeft, ebiten.KeyA},
		Buttons: []ebiten.StandardGamepadButton{ebiten.StandardGamepadButtonLeftLeft},
	})
	engine.Bind("move_right", engine.Binding{
		Keys:    []ebiten.Key{ebiten.KeyArrowRight, ebiten.KeyD},
		Buttons: []ebiten.StandardGamepadButton{ebiten.StandardGamepadButtonLeftRight},
	})
	engine.Bind("jump", engine.Binding{
		Keys:    []ebiten.Key{ebiten.KeySpace},
		Buttons: []ebiten.StandardGamepadButton{ebiten.StandardGamepadButtonRightBottom}, // "A"
	})

	eng.Scenes.Goto(newLevel())

	if err := eng.Run("osen platformer"); err != nil {
		log.Fatal(err)
	}
}

func newLevel() engine.Node {
	scene := engine.NewScene()

	// Floor and a couple of platforms -- static bodies, immovable.
	scene.AddChild(
		block(screenW/2, screenH-16, screenW, 32, color.RGBA{R: 70, G: 70, B: 90, A: 255}),
	)
	scene.AddChild(block(180, 360, 160, 24, color.RGBA{R: 90, G: 110, B: 70, A: 255}))
	scene.AddChild(block(460, 280, 160, 24, color.RGBA{R: 90, G: 110, B: 70, A: 255}))

	// A dynamic crate the player can push and stand on.
	scene.AddChild(crate(320, 100))

	player := NewPlayer()
	player.Transform().Position = engine.Vector2{X: 80, Y: 80}
	scene.AddChild(player)

	scene.AddChild(NewHUD())

	return scene
}

// block is a static body sized to w×h with a filled sprite child for visuals.
// The shape and the sprite both center on the body origin, so they line up.
func block(x, y, w, h float64, c color.Color) *engine.Body {
	b := engine.NewStaticBody(engine.RectShape{HalfWidth: w / 2, HalfHeight: h / 2})
	b.Transform().Position = engine.Vector2{X: x, Y: y}

	img := ebiten.NewImage(int(w), int(h))
	img.Fill(c)
	b.AddChild(engine.NewSprite(img))

	return b
}

// crate is a dynamic 28×28 body (falls, gets pushed). NewBody defaults
// GravityScale to 1, so it just needs a visual.
func crate(x, y float64) *engine.Body {
	const size = 28

	b := engine.NewBody(engine.RectShape{HalfWidth: size / 2, HalfHeight: size / 2})
	b.Transform().Position = engine.Vector2{X: x, Y: y}

	img := ebiten.NewImage(size, size)
	img.Fill(color.RGBA{R: 200, G: 150, B: 80, A: 255})
	b.AddChild(engine.NewSprite(img))

	return b
}

// Player is a custom node that IS a physics body: it embeds RigidBody (velocity
// + gravity, moved by PhysicsWorld) and CollisionState (to tell when it's
// standing on something), and implements Collidable so the systems pick it up.
type Player struct {
	engine.BaseNode
	engine.RigidBody
	engine.CollisionState
}

func NewPlayer() *Player {
	p := engine.InitNode(&Player{})
	p.GravityScale = 1

	img := ebiten.NewImage(28, 40)
	img.Fill(color.RGBA{R: 80, G: 180, B: 255, A: 255})
	p.AddChild(engine.NewSprite(img))

	return p
}

func (p *Player) Shape() engine.Shape { return engine.RectShape{HalfWidth: 14, HalfHeight: 20} }
func (p *Player) Layer() uint32       { return 1 }
func (p *Player) Mask() uint32        { return 0xFFFFFFFF }

func (p *Player) Update(dt float64) {
	vx := 0.0
	if engine.IsActionPressed("move_left") {
		vx -= playerSpeed
	}

	if engine.IsActionPressed("move_right") {
		vx += playerSpeed
	}

	p.Velocity.X = vx

	// Grounded heuristic: touching something while not moving upward. Good
	// enough for a demo -- it also reads true when pressed against a wall while
	// falling. ponytail: probe a body directly below if wall-jumping shows up.
	grounded := p.IsColliding() && p.Velocity.Y >= 0
	if grounded && engine.IsActionJustPressed("jump") {
		p.Velocity.Y = -jumpSpeed
	}
}

// HUD draws the controls in screen space.
type HUD struct {
	engine.BaseNode
}

func NewHUD() *HUD { return engine.InitNode(&HUD{}) }

func (h *HUD) Draw(screen *ebiten.Image) {
	engine.DrawText(
		screen,
		"A/D or arrows or gamepad: move   Space/A: jump",
		engine.TextOptions{X: 8, Y: 8},
	)
}
