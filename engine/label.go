package engine

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/basicfont"
)

// DefaultFace is the font used by Label and DrawText when no face is set. It is
// the stdlib bitmap face (no font file needed). Replace it once at startup to
// theme all text. ponytail: one global face, add per-Label faces if a screen
// needs mixed fonts.
var DefaultFace text.Face = text.NewGoXFace(basicfont.Face7x13)

// TextOptions configures DrawText. The zero value draws white text with the
// DefaultFace at the screen origin, so callers set only what they care about.
type TextOptions struct {
	X, Y  float64
	Color color.Color // nil = white
	Face  text.Face   // nil = DefaultFace
}

// DrawText draws a string in screen space — the simplest path for HUD text
// (score, HP, debug) drawn directly from a node's Draw.
func DrawText(screen *ebiten.Image, s string, opts TextOptions) {
	clr := opts.Color
	if clr == nil {
		clr = color.White
	}

	face := opts.Face
	if face == nil {
		face = DefaultFace
	}

	op := &text.DrawOptions{}
	op.GeoM.Translate(opts.X, opts.Y)
	op.ColorScale.ScaleWithColor(clr)

	text.Draw(screen, s, face, op)
}

// TextWidth is the advance width of s in the DefaultFace, in pixels — for
// laying out text that follows other text on the same line (e.g. a coloured
// name then the rest of a log line).
func TextWidth(s string) float64 { return text.Advance(s, DefaultFace) }

// Label is a thin text node positioned by its transform (top-left origin). For
// fixed HUD text leave it at the scene root so the camera does not move it.
type Label struct {
	BaseNode
	Text  string
	Color color.Color // nil = white
	Face  text.Face   // nil = DefaultFace
}

func NewLabel(s string) *Label {
	return InitNode(&Label{Text: s})
}

func (l *Label) Draw(screen *ebiten.Image) {
	if l.Text == "" {
		return
	}

	clr := l.Color
	if clr == nil {
		clr = color.White
	}

	face := l.Face
	if face == nil {
		face = DefaultFace
	}

	op := &text.DrawOptions{}
	op.GeoM = worldGeoM(l.GlobalTransform())
	op.ColorScale.ScaleWithColor(clr)

	text.Draw(screen, l.Text, face, op)
}
