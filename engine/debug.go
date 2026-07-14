package engine

import (
	"fmt"
	"image/color"
	"math"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// shapeStrokeWidth is the outline thickness for Engine.DebugShapes.
const shapeStrokeWidth = 1.5

const defaultShapeGray = 200 // RGB channel value of defaultShapeColor

// defaultShapeColor outlines a Collidable with no DebugShapeColorer.
var defaultShapeColor color.Color = color.RGBA{ //nolint:gochecknoglobals
	R: defaultShapeGray, G: defaultShapeGray, B: defaultShapeGray, A: 255, //nolint:mnd
}

// Debug overlay layout: labels that land on the same screen point stack one
// line down each (a child at local origin draws right on its parent), and every
// label sits on a translucent box so overlaps stay readable.
const (
	debugStagger = 20 // px down between labels sharing one screen point
	debugPad     = 2  // px of box around the text
)

// DebugInfoer is an optional capability: a node implementing it controls the
// text the debug overlay draws above it (see Engine.Debug). Without it the
// overlay falls back to the node's Name and ID -- the same optional-interface
// pattern as Collidable/Synchronizable, so most nodes implement nothing and are
// still labelled.
//
//	func (p *Player) DebugInfo() string { return fmt.Sprintf("Player HP:%d", p.HP) }
type DebugInfoer interface {
	DebugInfo() string
}

// DebugShapeColorer is DebugInfoer's counterpart for Engine.DebugShapes: a
// Collidable implementing it picks its own outline colour instead of
// defaultShapeColor. The engine has no notion of "hitbox" vs "hurtbox" --
// that's for the game's own node types to decide:
//
//	func (h *Hitbox) DebugShapeColor() color.Color { return color.RGBA{R: 220, A: 255} }
type DebugShapeColorer interface {
	DebugShapeColor() color.Color
}

// debugBox is the 1x1 translucent-dark texture stretched behind each label. It
// is built lazily (not at package init) so the engine package can be imported by
// a headless build -- the network server -- without ever creating a GPU image.
var (
	debugBoxOnce sync.Once     //nolint:gochecknoglobals
	debugBox     *ebiten.Image //nolint:gochecknoglobals
)

func debugBackground() *ebiten.Image {
	debugBoxOnce.Do(func() {
		debugBox = ebiten.NewImage(1, 1)
		debugBox.Fill(color.RGBA{A: 160}) //nolint:mnd // ~60% black
	})

	return debugBox
}

// drawDebug paints the debug overlay: an FPS/TPS readout in the corner plus a
// label over every node. Engine.Draw calls it while the tree is still in screen
// space (globalCache holds screen coords at that point, before the world cache
// is restored), so each node's GlobalTransform().Position is where it was drawn.
func (e *Engine) drawDebug(screen *ebiten.Image) {
	// Stack only labels that truly share a screen point: count how many already
	// landed at each rounded position and push the next one down a line. A node
	// at its own spot stays put -- tree depth alone never moves a label, so a
	// deep node with nothing above it isn't pushed off into space.
	//
	// ponytail: O(1) bucket per node, exact-position key -- two nodes a pixel
	// apart don't stack. Fine for "a child sits on its parent"; widen the key
	// only if some view needs near-miss clustering.
	stacked := map[[2]int]int{}

	walk(e.Scenes.Root, func(n Node) {
		p := n.GlobalTransform().Position
		key := [2]int{int(math.Round(p.X)), int(math.Round(p.Y))}
		drawDebugText(screen, DebugLabel(n), p.X, p.Y+float64(stacked[key]*debugStagger))
		stacked[key]++
	})

	drawDebugText(screen, fmt.Sprintf("FPS %.0f  TPS %.0f",
		ebiten.ActualFPS(), ebiten.ActualTPS()), 4, 4) //nolint:mnd
}

// drawDebugShapes outlines every Collidable using toSAT -- the same
// world-space proxy satOverlap tests against, so a rotated RectShape draws as
// its true parallelogram, not the axis-aligned AABB.
func (e *Engine) drawDebugShapes(screen *ebiten.Image) {
	walk(e.Scenes.Root, func(n Node) {
		c, ok := n.(Collidable)
		if !ok {
			return
		}

		clr := defaultShapeColor
		if dc, ok := n.(DebugShapeColorer); ok {
			clr = dc.DebugShapeColor()
		}

		drawShapeOutline(screen, toSAT(c), clr)
	})
}

// drawShapeOutline strokes a satShape: a circle, or a polygon's 4 edges.
func drawShapeOutline(screen *ebiten.Image, s satShape, clr color.Color) {
	if s.circle {
		vector.StrokeCircle(
			screen, float32(s.center.X), float32(s.center.Y), float32(s.radius),
			shapeStrokeWidth, clr, true,
		)

		return
	}

	for i, p := range s.pts {
		next := s.pts[(i+1)%len(s.pts)]
		vector.StrokeLine(
			screen, float32(p.X), float32(p.Y), float32(next.X), float32(next.Y),
			shapeStrokeWidth, clr, true,
		)
	}
}

// drawDebugText draws s at (x,y) over a translucent box sized to the text, so
// overlapping labels stay legible.
func drawDebugText(screen *ebiten.Image, s string, x, y float64) {
	w, h := text.Measure(s, DefaultFace, debugLineHeight())

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(w+2*debugPad, h+2*debugPad)
	op.GeoM.Translate(x-debugPad, y-debugPad)
	screen.DrawImage(debugBackground(), op)

	DrawText(screen, s, TextOptions{X: x, Y: y})
}

// debugLineHeight is the DefaultFace's line height, used to size both Measure and
// the backing box.
func debugLineHeight() float64 {
	m := DefaultFace.Metrics()

	return m.HAscent + m.HDescent + m.HLineGap
}

// DebugLabel computes the text the overlay draws over a node. It's a package
// variable so a game can replace the default labelling for every node at once --
// e.g. append network ids or a one-shot tag that the engine has no business
// knowing about. Wrap DefaultDebugLabel to keep the built-in text and add to it:
//
//	engine.DebugLabel = func(n engine.Node) string {
//		return engine.DefaultDebugLabel(n) + fmt.Sprintf(" net:%d", n.NetworkID())
//	}
var DebugLabel = DefaultDebugLabel //nolint:gochecknoglobals

// DefaultDebugLabel is the built-in per-node label: its DebugInfo() if it
// implements DebugInfoer, else "Name ID:id" (or just "ID:id" when unnamed).
func DefaultDebugLabel(n Node) string {
	if d, ok := n.(DebugInfoer); ok {
		return d.DebugInfo()
	}

	if name := n.Name(); name != "" {
		return fmt.Sprintf("%s ID:%d", name, n.ID())
	}

	return fmt.Sprintf("ID:%d", n.ID())
}
