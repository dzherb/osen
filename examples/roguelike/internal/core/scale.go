package core

// Scale is a MIGRATION constant, not a unit. It converts the game's old
// "on-screen sized" numbers into world units (the player used to be drawn at
// 64px and is 310 world units tall). Everything spatial -- sizes, positions,
// speeds, radii, knockback -- was migrated as `old * Scale`, so gameplay feel is
// unchanged while the world is now expressed in the same units as the sprites.
//
// Policy (see the roguelike README "Units & scale" for the full guide):
//   - NEW content: write raw world units. Do NOT use `* Scale` in new code.
//   - Phase it out opportunistically: when you tune an existing `X * Scale`
//     constant, inline its plain world value (e.g. 40*Scale -> 194). No big-bang
//     pass. Delete Scale once nothing references it.
//   - World units are decoupled from art resolution via each sprite's draw scale
//     (worldSize / artPx); Scale has nothing to do with changing art resolution.
const Scale = 310.0 / 64.0 // player art height / old on-screen height
