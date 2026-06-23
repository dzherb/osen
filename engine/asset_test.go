package engine

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pngFS(t *testing.T, name string, w, h int) fstest.MapFS {
	t.Helper()

	src := image.NewRGBA(image.Rect(0, 0, w, h))
	src.Set(0, 0, color.RGBA{R: 255, A: 255})

	var buf bytes.Buffer

	require.NoError(t, png.Encode(&buf, src))

	return fstest.MapFS{name: &fstest.MapFile{Data: buf.Bytes()}}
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
