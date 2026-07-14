package engine

import (
	"github.com/hajimehoshi/ebiten/v2"
)

// AnimatedSprite is a Sprite that flips through a slice of frames at a fixed
// rate. It embeds Sprite, so it draws identically (same center pivot, same
// transform handling) -- Update just swaps Sprite.Image to the current frame.
// Frames are plain *ebiten.Image, so they can come from a sprite sheet sliced
// with NewTileSet (TileSet.Frame) or be built by hand.
//
// ponytail: always-loops, no one-shot/ping-pong modes. Add when a demo needs
// them; until then Playing=false (or swapping Frames) covers stop/restart.
type AnimatedSprite struct {
	Sprite

	Frames  []*ebiten.Image
	FPS     float64 // frames/sec; <=0 freezes on the current frame
	Playing bool    // false pauses on the current frame

	frame int
	acc   float64 // accumulated frames-worth of time, fractional
}

func NewAnimatedSprite(frames []*ebiten.Image, fps float64) *AnimatedSprite {
	a := &AnimatedSprite{Frames: frames, FPS: fps, Playing: true}
	a.Alpha = 1

	if len(frames) > 0 {
		a.Image = frames[0]
		a.Origin = CenterOrigin(a.Image) // frames share one origin; set Origin to move it
	}

	return InitNode(a)
}

func (a *AnimatedSprite) Update(dt float64) {
	if !a.Playing || a.FPS <= 0 || len(a.Frames) == 0 {
		return
	}

	a.acc += dt * a.FPS
	steps := int(a.acc)
	a.acc -= float64(steps)
	a.frame = (a.frame + steps) % len(a.Frames)
	a.Image = a.Frames[a.frame]
}
