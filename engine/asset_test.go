package engine

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"testing/fstest"

	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/gofont/goregular"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()

	src := image.NewRGBA(image.Rect(0, 0, w, h))
	src.Set(0, 0, color.RGBA{R: 255, A: 255})

	var buf bytes.Buffer

	require.NoError(t, png.Encode(&buf, src))

	return buf.Bytes()
}

func pngFS(t *testing.T, name string, w, h int) fstest.MapFS {
	t.Helper()

	return fstest.MapFS{name: &fstest.MapFile{Data: pngBytes(t, w, h)}}
}

func TestLoadImage(t *testing.T) {
	t.Parallel()

	img, err := LoadImage(pngFS(t, "x.png", 4, 6), "x.png")
	require.NoError(t, err)
	require.NotNil(t, img)
	assert.Equal(t, 4, img.Bounds().Dx())
	assert.Equal(t, 6, img.Bounds().Dy())
}

func TestLoadImageErrors(t *testing.T) {
	t.Parallel()

	_, err := LoadImage(fstest.MapFS{}, "missing.png")
	assert.Error(t, err)

	bad := fstest.MapFS{"bad.png": &fstest.MapFile{Data: []byte("not an image")}}
	_, err = LoadImage(bad, "bad.png")
	assert.Error(t, err)
}

func TestAssetCacheReusesInstance(t *testing.T) {
	t.Parallel()

	cache := NewAssetCache(pngFS(t, "x.png", 2, 2))

	a := cache.Image("x.png")
	b := cache.Image("x.png")
	assert.Same(t, a, b) // decoded/uploaded once, shared
}

func TestLoadFont(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{"go.ttf": &fstest.MapFile{Data: goregular.TTF}}

	face, err := LoadFont(fsys, "go.ttf", 16)
	require.NoError(t, err)
	require.NotNil(t, face)

	w, h := text.Measure("hi", face, 0)
	assert.Positive(t, w)
	assert.Positive(t, h)
}

func TestLoadFontErrors(t *testing.T) {
	t.Parallel()

	_, err := LoadFont(fstest.MapFS{}, "missing.ttf", 16)
	assert.Error(t, err)

	bad := fstest.MapFS{"bad.ttf": &fstest.MapFile{Data: []byte("not a font")}}
	_, err = LoadFont(bad, "bad.ttf", 16)
	assert.Error(t, err)
}

func TestAssetCacheFontReusesSource(t *testing.T) {
	t.Parallel()

	cache := NewAssetCache(fstest.MapFS{"go.ttf": &fstest.MapFile{Data: goregular.TTF}})

	a, ok := cache.Font("go.ttf", 12).(*text.GoTextFace)
	require.True(t, ok)
	b, ok := cache.Font("go.ttf", 24).(*text.GoTextFace)
	require.True(t, ok)

	assert.Same(t, a.Source, b.Source) // parsed once, shared across sizes
	assert.NotEqual(t, a.Size, b.Size)
}
