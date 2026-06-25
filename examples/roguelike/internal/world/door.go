package world

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

const doorSize = 56

var doorColor = color.RGBA{R: 210, G: 180, B: 90, A: 255} //nolint:gochecknoglobals

// Door is a trigger zone on a wall that moves a touching player to a linked
// room. It is a Collidable (detected by CollisionWorld) but not a RigidBody, so
// it never pushes anything -- the player walks into it freely. Enemies are on a
// different mask and ignore doors, so they stay confined by the solid walls.
type Door struct {
	engine.BaseNode
	engine.CollisionState

	target     *Room
	entryLocal engine.Vector2
	active     bool // off on the client: doors are inert decoration there
}

func NewDoor(localPos engine.Vector2, target *Room, entryLocal engine.Vector2) *Door {
	d := engine.InitNode(&Door{target: target, entryLocal: entryLocal, active: true})
	d.Transform().Position = localPos
	d.SetName("Door")

	if !core.Headless {
		d.AddChild(engine.NewSprite(doorImage()))
	}

	return d
}

func (d *Door) Shape() engine.Shape {
	return engine.RectShape{HalfWidth: doorSize / 2, HalfHeight: doorSize / 2}
}
func (d *Door) Layer() uint32 { return core.LayerDoor }
func (d *Door) Mask() uint32  { return core.LayerPlayer }

func (d *Door) Update(float64) {
	if !d.active {
		return
	}

	for _, c := range d.JustEntered() {
		if p, ok := c.(*player.Player); ok && p.CanUseDoor() {
			p.EnterRoom(d.target, d.entryLocal)
		}
	}
}

var doorImg *ebiten.Image //nolint:gochecknoglobals

func doorImage() *ebiten.Image {
	if doorImg == nil {
		doorImg = core.SolidImage(doorSize, doorColor)
	}

	return doorImg
}
