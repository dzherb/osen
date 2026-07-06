package core

// baselineScreenH is the startup resolution's height (see level.resolutions),
// the reference size at which UI text/icons draw at their native pixel size.
const baselineScreenH = 480.0

// UIScale is the resolution-independent HUD/menu scale: text and fixed-size
// icons (hearts, etc.) multiply their size by this so they read at the same
// relative size at every selectable resolution, mirroring how the world
// camera already derives its zoom from screenH (see level.deriveZoom).
func UIScale(screenH float64) float64 {
	return screenH / baselineScreenH
}
