// Package core holds the roguelike's shared simulation primitives: collision
// layers, Health/Damageable, the melee Hitbox, the net-role mixin, the generic
// FSM, and small tree/draw/math helpers. Every entity package (player, enemy,
// world) imports it; core itself depends only on engine, so it never forms an
// import cycle with the concrete entity types -- those talk to it through
// interfaces (Damageable/Hittable/Shovable).
package core

// Collision layers. Detection (CollisionWorld) and push-out (PhysicsWorld)
// share these bits, but Resolve only acts on RigidBody nodes -- so a Hitbox on
// LayerPlayerHit is detected against enemies yet never physically pushes them.
const (
	LayerWall      uint32 = 1 << 0 // static room borders
	LayerPlayer    uint32 = 1 << 1 // player bodies (stop at walls)
	LayerEnemy     uint32 = 1 << 2 // enemy bodies (stop at walls)
	LayerPlayerHit uint32 = 1 << 3 // a player's swing area (detect-only)
	LayerDoor      uint32 = 1 << 4 // room-transition trigger (detect-only, player-only)
	LayerEnemyShot uint32 = 1 << 5 // enemy projectile (hits players and walls)
)

// Draw layering. Entities (player, enemies) live at scene level so z-index
// orders them together: rooms (environment) draw first, then corpses, then
// living bodies on top. Corpses must outrank the room subtree, so ZRoom < ZCorpse.
const (
	ZRoom   = -10 // room environment subtree (floor/walls/doors): behind entities
	ZCorpse = -5  // dead bodies: behind living entities, above the environment
	ZShot   = 1   // enemy projectile: above living entities
	ZBlood  = 1   // blood particles: above living entities
)
