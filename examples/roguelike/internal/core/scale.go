package core

// Scale converts the game's old "on-screen sized" world units into native ones,
// where 1 world unit == 1 source-art pixel. The player art is 310px tall and used
// to be drawn at 64px, so everything spatial (sizes, positions, speeds, radii,
// knockback) is authored at native scale = old * Scale. The camera zooms out to
// put it back on screen at a comfortable size, so gameplay feel is unchanged --
// this is purely a units change so new visuals can be laid out relative to the
// real sprite sizes (the player is 310 units tall) instead of a shrink factor.
//
// Existing constants keep `* core.Scale` to preserve their tuned feel exactly;
// brand-new content should just be written in native units directly.
const Scale = 310.0 / 64.0 // player art height / old on-screen height
