package engine

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg" // register JPEG decoder for image.Decode
	_ "image/png"  // register PNG decoder for image.Decode
	"io/fs"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

// LoadImage decodes a PNG or JPEG from any fs.FS (an embed.FS baked into the
// binary, or os.DirFS for hot-reload in dev) and uploads it as an *ebiten.Image.
// The format is detected from the data, not the file name. Load at startup and
// hold the result -- decoding plus the GPU upload is not free, so never call
// this from Draw.
func LoadImage(fsys fs.FS, name string) (*ebiten.Image, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}

	defer func() { _ = f.Close() }()

	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("osen: decode %q: %w", name, err)
	}

	return ebiten.NewImageFromImage(img), nil
}

// MustLoadImage is LoadImage that panics on error, for embedded assets loaded at
// init where a failure is a programmer error (a missing embed is a build-time
// mistake), e.g. `var playerImg = engine.MustLoadImage(assets, "player.png")`.
func MustLoadImage(fsys fs.FS, name string) *ebiten.Image {
	img, err := LoadImage(fsys, name)
	if err != nil {
		panic(err)
	}

	return img
}

// LoadFont parses a TrueType/OpenType font from any fs.FS and returns a text.Face
// at the given pixel size, usable as Label.Face, a TextOptions.Face, or assigned
// to DefaultFace to theme all text. Parsing re-reads the file each call; use an
// AssetCache (Font) to parse once and get cheap faces at several sizes.
func LoadFont(fsys fs.FS, name string, size float64) (text.Face, error) {
	src, err := loadFontSource(fsys, name)
	if err != nil {
		return nil, err
	}

	return &text.GoTextFace{Source: src, Size: size}, nil
}

// MustLoadFont is LoadFont that panics on error, for embedded fonts loaded at
// init (a missing embed is a build-time mistake).
func MustLoadFont(fsys fs.FS, name string, size float64) text.Face {
	face, err := LoadFont(fsys, name, size)
	if err != nil {
		panic(err)
	}

	return face
}

func loadFontSource(fsys fs.FS, name string) (*text.GoTextFaceSource, error) {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}

	src, err := text.NewGoTextFaceSource(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("osen: parse font %q: %w", name, err)
	}

	return src, nil
}

// AssetCache loads assets from an fs.FS and caches them by name, so a given path
// decodes/uploads once and is shared across every use -- Godot's ResourceLoader
// cache, but an explicit object you own rather than a global. Not safe for
// concurrent use: build it and pull from it on one goroutine (the game loop).
type AssetCache struct {
	fsys   fs.FS
	images map[string]*ebiten.Image
	sounds map[string]*Sound
	fonts  map[string]*text.GoTextFaceSource
}

func NewAssetCache(fsys fs.FS) *AssetCache {
	return &AssetCache{
		fsys:   fsys,
		images: map[string]*ebiten.Image{},
		sounds: map[string]*Sound{},
		fonts:  map[string]*text.GoTextFaceSource{},
	}
}

// Image returns the cached image for name, loading it on first use. A load error
// panics: with embedded assets a bad path is a programmer error, and this keeps
// call sites clean. Use TryImage when an asset may legitimately be absent.
func (c *AssetCache) Image(name string) *ebiten.Image {
	img, err := c.TryImage(name)
	if err != nil {
		panic(err)
	}

	return img
}

// TryImage is Image with an error instead of a panic.
func (c *AssetCache) TryImage(name string) (*ebiten.Image, error) {
	if img, ok := c.images[name]; ok {
		return img, nil
	}

	img, err := LoadImage(c.fsys, name)
	if err != nil {
		return nil, err
	}

	c.images[name] = img

	return img, nil
}

// Sound returns the cached Sound for name, loading it on first use (see Image
// for the panic-on-error rationale; use TrySound for the error form).
func (c *AssetCache) Sound(name string) *Sound {
	s, err := c.TrySound(name)
	if err != nil {
		panic(err)
	}

	return s
}

// TrySound is Sound with an error instead of a panic.
func (c *AssetCache) TrySound(name string) (*Sound, error) {
	if s, ok := c.sounds[name]; ok {
		return s, nil
	}

	s, err := LoadSound(c.fsys, name)
	if err != nil {
		return nil, err
	}

	c.sounds[name] = s

	return s, nil
}

// Font returns a text.Face for name at the given size. The parsed font source is
// cached, so different sizes of the same font reparse nothing (see Image for the
// panic-on-error rationale; use TryFont for the error form).
func (c *AssetCache) Font(name string, size float64) text.Face {
	face, err := c.TryFont(name, size)
	if err != nil {
		panic(err)
	}

	return face
}

// TryFont is Font with an error instead of a panic.
func (c *AssetCache) TryFont(name string, size float64) (text.Face, error) {
	src, ok := c.fonts[name]
	if !ok {
		var err error

		src, err = loadFontSource(c.fsys, name)
		if err != nil {
			return nil, err
		}

		c.fonts[name] = src
	}

	return &text.GoTextFace{Source: src, Size: size}, nil
}
