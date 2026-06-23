package engine

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// EmptyTile marks a cell with no tile -- TileMapLayer skips it when drawing.
// A freshly created layer is all-empty.
const EmptyTile = -1

// TileSet slices one source image into fixed-size tiles, indexed 0-based in
// row-major order (left-to-right, top-to-bottom) -- the same convention Tiled
// uses, so a hand-authored []int or an imported map line up. Sub-images are
// pre-sliced once here so Draw never allocates and every tile shares the one
// source texture (which is what lets ebiten batch the whole layer into a
// handful of GPU draw calls).
type TileSet struct {
	TileW, TileH int

	tiles []*ebiten.Image
}

func NewTileSet(img *ebiten.Image, tileW, tileH int) *TileSet {
	b := img.Bounds()
	cols, rows := b.Dx()/tileW, b.Dy()/tileH

	tiles := make([]*ebiten.Image, 0, cols*rows)
	for y := range rows {
		for x := range cols {
			r := image.Rect(x*tileW, y*tileH, (x+1)*tileW, (y+1)*tileH)
			tiles = append(tiles, img.SubImage(r).(*ebiten.Image))
		}
	}

	return &TileSet{TileW: tileW, TileH: tileH, tiles: tiles}
}

// Count is how many tiles the set holds; valid indices are 0..Count()-1.
func (ts *TileSet) Count() int { return len(ts.tiles) }

// Frame returns tile i as an image (nil if out of range) -- e.g. to feed a
// contiguous run of sheet cells into an AnimatedSprite.
func (ts *TileSet) Frame(i int) *ebiten.Image {
	if i < 0 || i >= len(ts.tiles) {
		return nil
	}

	return ts.tiles[i]
}

// TileMapLayer paints a Cols x Rows grid of tiles from a TileSet. It is one
// node holding a flat []int of indices -- not a node per tile -- so a large
// map costs one node, not thousands.
//
// Unlike Sprite (which pivots on its image center), a layer's local origin is
// its top-left corner: local point (col*TileW, row*TileH) is the top-left of
// cell (col,row). This matches tile-editor coordinates and keeps cell math
// trivial. The layer still rides the normal transform tree, so positioning,
// scaling, or parenting it works like any other node.
type TileMapLayer struct {
	BaseNode

	Set        *TileSet
	Cols, Rows int

	tiles []int // row-major, len == Cols*Rows, EmptyTile == none
}

func NewTileMapLayer(set *TileSet, cols, rows int) *TileMapLayer {
	t := make([]int, cols*rows)
	for i := range t {
		t[i] = EmptyTile
	}

	return InitNode(&TileMapLayer{Set: set, Cols: cols, Rows: rows, tiles: t})
}

// At returns the tile index at (col,row), or EmptyTile if the cell is empty or
// out of bounds. Game code can sample this under an entity for tile collision
// (see CellAt) without any per-tile collider nodes.
func (l *TileMapLayer) At(col, row int) int {
	if col < 0 || col >= l.Cols || row < 0 || row >= l.Rows {
		return EmptyTile
	}

	return l.tiles[row*l.Cols+col]
}

// SetTile writes a tile index into a cell; out-of-bounds writes are ignored.
func (l *TileMapLayer) SetTile(col, row, idx int) {
	if col < 0 || col >= l.Cols || row < 0 || row >= l.Rows {
		return
	}

	l.tiles[row*l.Cols+col] = idx
}

// Fill sets every cell to idx.
func (l *TileMapLayer) Fill(idx int) {
	for i := range l.tiles {
		l.tiles[i] = idx
	}
}

// CellAt converts a world-space point to its (col,row), which may be negative
// or past the grid -- pair it with At, which bounds-checks. This is the whole
// tile-collision story: sample the cells an entity overlaps and treat
// non-empty ones as solid. No collider per tile, nothing registered.
func (l *TileMapLayer) CellAt(world Vector2) (col, row int) {
	local := l.GlobalTransform().Unapply(world)

	return int(math.Floor(local.X / float64(l.Set.TileW))),
		int(math.Floor(local.Y / float64(l.Set.TileH)))
}

func (l *TileMapLayer) Draw(screen *ebiten.Image) {
	if l.Set == nil || l.Cols <= 0 || l.Rows <= 0 {
		return
	}

	gt := l.GlobalTransform()
	tw, th := float64(l.Set.TileW), float64(l.Set.TileH)

	minCol, minRow, maxCol, maxRow := l.visibleCells(screen.Bounds(), gt, tw, th)

	// One op reused across every tile (GeoM reset per cell) so a big layer
	// doesn't allocate per tile each frame. A tile's top-left sits at local
	// (col*tw,row*th); applying the layer transform lands it at
	// gt.Apply(localTopLeft), consistent with collision/picking on this node.
	op := &ebiten.DrawImageOptions{}

	for row := minRow; row <= maxRow; row++ {
		for col := minCol; col <= maxCol; col++ {
			idx := l.tiles[row*l.Cols+col]
			if idx < 0 || idx >= l.Set.Count() {
				continue
			}

			op.GeoM.Reset()
			op.GeoM.Translate(float64(col)*tw, float64(row)*th)
			op.GeoM.Scale(gt.Scale.X, gt.Scale.Y)
			op.GeoM.Rotate(gt.Rotation)
			op.GeoM.Translate(gt.Position.X, gt.Position.Y)
			screen.DrawImage(l.Set.tiles[idx], op)
		}
	}
}

// visibleCells returns the inclusive cell window overlapping the view. It
// un-transforms the four view corners into the layer's local space and takes
// their AABB, so the cull is correct under translation, scale, and rotation.
// The window is clamped to the grid; a mis-included edge cell (when the layer
// is partly off-screen) is still drawn at its true off-screen position and
// clipped, so a loose cull only ever wastes work, never draws wrong.
func (l *TileMapLayer) visibleCells(
	view image.Rectangle,
	gt Transform,
	tw, th float64,
) (minCol, minRow, maxCol, maxRow int) {
	corners := [4]Vector2{
		{X: float64(view.Min.X), Y: float64(view.Min.Y)},
		{X: float64(view.Max.X), Y: float64(view.Min.Y)},
		{X: float64(view.Max.X), Y: float64(view.Max.Y)},
		{X: float64(view.Min.X), Y: float64(view.Max.Y)},
	}

	lo := gt.Unapply(corners[0])
	hi := lo

	for _, c := range corners[1:] {
		p := gt.Unapply(c)
		lo.X, lo.Y = math.Min(lo.X, p.X), math.Min(lo.Y, p.Y)
		hi.X, hi.Y = math.Max(hi.X, p.X), math.Max(hi.Y, p.Y)
	}

	minCol = clampCell(int(math.Floor(lo.X/tw)), l.Cols-1)
	maxCol = clampCell(int(math.Floor(hi.X/tw)), l.Cols-1)
	minRow = clampCell(int(math.Floor(lo.Y/th)), l.Rows-1)
	maxRow = clampCell(int(math.Floor(hi.Y/th)), l.Rows-1)

	return minCol, minRow, maxCol, maxRow
}

// clampCell clamps a cell index into [0, hi].
func clampCell(v, hi int) int {
	if v < 0 {
		return 0
	}

	if v > hi {
		return hi
	}

	return v
}
