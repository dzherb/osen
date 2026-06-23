package engine

import (
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/gofont/goregular"
)

func TestAssetLoader(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"a.png":  &fstest.MapFile{Data: pngBytes(t, 2, 2)},
		"go.ttf": &fstest.MapFile{Data: goregular.TTF},
	}
	cache := NewAssetCache(fsys)

	loader := NewAssetLoader(cache).Image("a.png").Font("go.ttf", 12)
	loader.Start()

	require.Eventually(t, loader.Done, time.Second, time.Millisecond)
	assert.InDelta(t, 1.0, loader.Progress(), 1e-9)
	require.NoError(t, loader.Err())
	assert.NotNil(t, cache.Image("a.png")) // available after Done
}

func TestAssetLoaderContinuesPastError(t *testing.T) {
	t.Parallel()

	cache := NewAssetCache(fstest.MapFS{"ok.png": &fstest.MapFile{Data: pngBytes(t, 1, 1)}})

	loader := NewAssetLoader(cache).Image("missing.png").Image("ok.png")
	loader.Start()

	require.Eventually(t, loader.Done, time.Second, time.Millisecond)
	assert.InDelta(t, 1.0, loader.Progress(), 1e-9) // finishes despite the failure
	assert.Error(t, loader.Err())
	assert.NotNil(t, cache.Image("ok.png")) // the good asset still loaded
}
