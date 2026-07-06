package level

import (
	"bytes"

	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
)

// baseFontSize is engine.DefaultFace's point size at the baseline resolution
// (see core.UIScale). ApplyResolution rebuilds the face at baseFontSize *
// UIScale(screenH): goregular is a vector font, so text/v2 rasterizes fresh
// glyphs at that size -- crisp at every resolution, unlike scaling a face's
// GeoM after the fact (which just stretches an already-rasterized bitmap).
const baseFontSize = 13.0

// goFontSource is parsed once (goregular.TTF is a compiled-in constant, so
// parsing it can't fail at runtime) and reused for every resized DefaultFace.
var goFontSource *text.GoTextFaceSource //nolint:gochecknoglobals

func rebuildDefaultFont(screenH float64) {
	if goFontSource == nil {
		src, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
		if err != nil {
			panic(err)
		}

		goFontSource = src
	}

	engine.DefaultFace = &text.GoTextFace{
		Source: goFontSource,
		Size:   baseFontSize * core.UIScale(screenH),
	}
}
