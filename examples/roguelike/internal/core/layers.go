// Package core holds the roguelike's shared simulation primitives: collision
// layers, Health, the Hit value with its Hitbox/Hurtbox pair, the net-role
// mixin, the generic FSM, and small tree/draw/math helpers. Every entity package
// (player, enemy, world) imports it; core itself depends only on engine, so it
// never forms an import cycle with the concrete entity types -- those talk to it
// through the Hittable interface.
package core

// Collision layers. Detection (CollisionWorld) and push-out (PhysicsWorld)
// share these bits, but Resolve only acts on RigidBody nodes -- so a Hitbox on
// LayerPlayerHit is detected against enemies yet never physically pushes them.
const (
	LayerWall       uint32 = 1 << 0 // static room borders
	LayerPlayer     uint32 = 1 << 1 // player bodies, at the feet (walls, doors, enemy push)
	LayerEnemy      uint32 = 1 << 2 // enemy bodies (stop at walls)
	LayerPlayerHit  uint32 = 1 << 3 // a player's swing hitbox (detect-only)
	LayerDoor       uint32 = 1 << 4 // room-transition trigger (detect-only, player-only)
	LayerEnemyShot  uint32 = 1 << 5 // enemy projectile (hits players and walls)
	LayerPlayerHurt uint32 = 1 << 6 // a player's torso hurtbox: what enemy hits damage (detect-only)
	LayerEnemyHurt  uint32 = 1 << 7 // an enemy's hurtbox: what player swings damage (detect-only)
	LayerEnemyHit   uint32 = 1 << 8 // an enemy's contact/melee hitbox (detect-only)
	LayerPickup     uint32 = 1 << 9 // a dropped item: pushes other pickups, stops at walls
)

// Draw layering. Living entities (players, enemies, projectiles) draw in world-Y
// order via DepthZ, so one lower on screen overlaps one higher -- top-down depth.
// Rooms and corpses sit in fixed bands BELOW every living entity (DepthZ is kept
// well above these by depthBase). Corpses must outrank the room, so ZRoom < ZCorpse.
const (
	ZRoom   = -10 // room environment subtree (floor/walls/doors): behind entities
	ZCorpse = -5  // dead bodies: behind living entities, above the environment
	ZBlood  = 1   // blood: a child of its enemy, so this only orders it above the body sprite
)

// ZOverlay sits above every DepthZ entity, for screen-space UI attached inside
// the scene (HUD, minimap) -- otherwise a living entity's DepthZ (~depthBase) far
// outranks a default-z overlay and the player draws on top of the HUD.
const ZOverlay = 1 << 30

// ZLighting is where the engine.LightLayer sits: above every entity (so the
// whole world is lit) but below ZOverlay (so the HUD/minimap draw on top of the
// lightmap, unlit -- lighting must never dim the UI).
const ZLighting = 1 << 29

// depthBase lifts DepthZ clear of the fixed bands above. Rooms sit at negative
// world Y (the floor grows up/left from the origin -- the start room is cell 0,0
// and a door leads to 0,-1), so a raw int(Y) would go negative and sort a living
// entity BELOW its room, hiding it behind the floor. The base just has to clear
// the lowest room; it cancels between two entities, so it never affects their
// relative order.
const depthBase = 1 << 20

// DepthZ is the draw order for a dynamic entity: its world Y (biased positive),
// so a lower entity draws in front. Recompute each frame from the entity's
// position (see the per-entity Update). ponytail: int(Y) is the whole trick --
// one sort key, no buckets; entities on the same row keep stable insertion order.
func DepthZ(y float64) int { return depthBase + int(y) }
