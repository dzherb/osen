package engine

import (
	"image"
	"testing"

	"github.com/stretchr/testify/assert"
)

// newTestLayer builds a layer whose TileSet has only the tile size set (no
// image): every method under test here -- At/SetTile/CellAt/visibleCells --
// needs TileW/TileH, not the pixels. Draw and TileSet slicing need ebiten and
// are covered by the examples/showcase run, per the package convention.
func newTestLayer(cols, rows int) *TileMapLayer {
	return NewTileMapLayer(&TileSet{TileW: 16, TileH: 16}, cols, rows)
}

func TestTileMapLayerStartsEmpty(t *testing.T) {
	t.Parallel()

	l := newTestLayer(4, 3)
	for row := range l.Rows {
		for col := range l.Cols {
			assert.Equal(t, EmptyTile, l.At(col, row))
		}
	}
}

func TestTileMapLayerSetAndOutOfBounds(t *testing.T) {
	t.Parallel()

	l := newTestLayer(4, 3)
	l.SetTile(2, 1, 7)
	assert.Equal(t, 7, l.At(2, 1))

	// Out-of-bounds reads return EmptyTile and writes are no-ops (no panic).
	assert.Equal(t, EmptyTile, l.At(-1, 0))
	assert.Equal(t, EmptyTile, l.At(0, 99))
	l.SetTile(99, 99, 3) // ignored
	assert.Equal(t, 7, l.At(2, 1))
}

func TestTileMapLayerFill(t *testing.T) {
	t.Parallel()

	l := newTestLayer(2, 2)
	l.Fill(5)
	assert.Equal(t, 5, l.At(0, 0))
	assert.Equal(t, 5, l.At(1, 1))
}

func TestCellAtRespectsTransform(t *testing.T) {
	t.Parallel()

	l := newTestLayer(10, 10)
	l.Transform().Position = Vector2{X: 100, Y: 50}
	refreshTransforms(l, NewTransform())

	col, row := l.CellAt(Vector2{X: 108, Y: 58}) // local (8,8)
	assert.Equal(t, 0, col)
	assert.Equal(t, 0, row)

	col, row = l.CellAt(Vector2{X: 132, Y: 82}) // local (32,32)
	assert.Equal(t, 2, col)
	assert.Equal(t, 2, row)

	// Points before the origin floor toward -inf, not toward zero.
	col, row = l.CellAt(Vector2{X: 92, Y: 42}) // local (-8,-8)
	assert.Equal(t, -1, col)
	assert.Equal(t, -1, row)
}

func TestVisibleCellsClampsToGrid(t *testing.T) {
	t.Parallel()

	l := newTestLayer(10, 10) // world span 0..160
	gt := NewTransform()

	// A view larger than the grid clamps to the full 0..9 window.
	minC, minR, maxC, maxR := l.visibleCells(image.Rect(0, 0, 1000, 1000), gt, 16, 16)
	assert.Equal(t, [4]int{0, 0, 9, 9}, [4]int{minC, minR, maxC, maxR})

	// A sub-view yields just the overlapping cells (inclusive, conservative).
	minC, minR, maxC, maxR = l.visibleCells(image.Rect(40, 40, 80, 80), gt, 16, 16)
	assert.Equal(t, [4]int{2, 2, 5, 5}, [4]int{minC, minR, maxC, maxR})
}
