package engine

import (
	"errors"
	"sync"
	"sync/atomic"
)

// AssetLoader loads a batch of assets on a background goroutine and reports
// progress, so the game loop keeps running and can draw a loading screen while
// it works (Godot's load_threaded_request/get + progress). Enqueue assets,
// Start, then poll Progress/Done/Err from your loading scene's Update -- the same
// poll style as Timer. Loaded assets land in the AssetCache, pulled by name.
//
// Decoding runs on one worker goroutine: image.Decode and font parsing are pure
// CPU, and ebiten image creation is safe off the main loop. Do not read the
// cache until Done is true -- the cache is not safe for concurrent use, and
// observing Done is the happens-before that publishes every loaded asset.
type AssetLoader struct {
	cache *AssetCache
	jobs  []func() error

	total    int
	loaded   atomic.Int64
	finished atomic.Bool

	mu   sync.Mutex
	errs []error
}

func NewAssetLoader(cache *AssetCache) *AssetLoader {
	return &AssetLoader{cache: cache}
}

// Image enqueues an image to load; chains, call before Start.
func (l *AssetLoader) Image(name string) *AssetLoader {
	return l.Task(func() error {
		_, err := l.cache.TryImage(name)

		return err
	})
}

// Sound enqueues a sound to load; chains, call before Start.
func (l *AssetLoader) Sound(name string) *AssetLoader {
	return l.Task(func() error {
		_, err := l.cache.TrySound(name)

		return err
	})
}

// Font enqueues a font (at size) to load; chains, call before Start.
func (l *AssetLoader) Font(name string, size float64) *AssetLoader {
	return l.Task(func() error {
		_, err := l.cache.TryFont(name, size)

		return err
	})
}

// Start kicks off background loading. Call it once, after enqueuing.
func (l *AssetLoader) Start() {
	l.total = len(l.jobs)

	go func() {
		for _, job := range l.jobs {
			if err := job(); err != nil {
				l.mu.Lock()
				l.errs = append(l.errs, err)
				l.mu.Unlock()
			}

			l.loaded.Add(1)
		}

		l.finished.Store(true)
	}()
}

// Progress is the fraction loaded so far, 0..1 (1 when there is nothing to do).
func (l *AssetLoader) Progress() float64 {
	if l.total == 0 {
		return 1
	}

	return float64(l.loaded.Load()) / float64(l.total)
}

// Done reports that every enqueued asset has been processed (whether or not some
// failed -- check Err).
func (l *AssetLoader) Done() bool { return l.finished.Load() }

// Err returns the joined errors of any assets that failed, or nil. Loading
// continues past a failure, so Done still becomes true.
func (l *AssetLoader) Err() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	return errors.Join(l.errs...)
}

// Task enqueues arbitrary load-time work as one progress step -- building an
// atlas, warming a cache, parsing level data -- alongside asset loads. Chains,
// call before Start.
func (l *AssetLoader) Task(fn func() error) *AssetLoader {
	l.jobs = append(l.jobs, fn)

	return l
}
