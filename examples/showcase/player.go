package main

import (
	"fmt"
	"image/color"
	"log"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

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
	p.SetName("Player")

	p.Sprite = engine.NewSprite(normal)
	p.Sprite.SetName("PlayerSprite")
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

// DebugInfo makes the debug overlay (F3) label the player with live HP instead
// of the default Name+ID -- the optional engine.DebugInfoer capability.
func (p *Player) DebugInfo() string { return fmt.Sprintf("Player HP:%d/%d", p.HP, p.MaxHP) }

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

		if !engine.IsActionPressed("grab") {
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

	engine.InitNode(hb)
	hb.SetName("HealthBar")

	return hb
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

	o := engine.InitNode(&Orbiter{pixel: img, Radius: radius, Speed: speed})
	o.SetName("Orbiter")

	return o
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
	rig := engine.InitNode(&CameraRig{cam: cam, target: target})
	rig.SetName("CameraRig")

	return rig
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
